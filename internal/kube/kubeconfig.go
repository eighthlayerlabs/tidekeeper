package kube

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// kubeconfig is the subset of a kubeconfig file tidekeeper reads.
type kubeconfig struct {
	CurrentContext string `yaml:"current-context"`
	Contexts       []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster string `yaml:"cluster"`
			User    string `yaml:"user"`
		} `yaml:"context"`
	} `yaml:"contexts"`
	Clusters []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server                   string `yaml:"server"`
			CertificateAuthorityData string `yaml:"certificate-authority-data"`
			CertificateAuthority     string `yaml:"certificate-authority"`
			InsecureSkipTLSVerify    bool   `yaml:"insecure-skip-tls-verify"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
	Users []struct {
		Name string   `yaml:"name"`
		User kubeUser `yaml:"user"`
	} `yaml:"users"`
}

type kubeUser struct {
	Token                 string         `yaml:"token"`
	ClientCertificateData string         `yaml:"client-certificate-data"`
	ClientKeyData         string         `yaml:"client-key-data"`
	Exec                  map[string]any `yaml:"exec"`
	AuthProvider          map[string]any `yaml:"auth-provider"`
}

// fromKubeconfig reads the current context of the referenced kubeconfig.
// Only embedded credentials are supported: exec plugins need executables
// that distroless images lack. The server must be the allowlisted endpoint.
func fromKubeconfig(c *Config, cl config.Cluster, e Env) error {
	raw, err := e.Secrets.Role(cl.Auth, "kubeconfig")
	if err != nil {
		return err
	}
	var kc kubeconfig
	if err := yaml.Unmarshal([]byte(raw), &kc); err != nil {
		return errors.New("kubeconfig: invalid YAML")
	}
	clusterName, userName, err := kc.current()
	if err != nil {
		return err
	}
	if err := kc.applyCluster(c, cl, clusterName, e); err != nil {
		return err
	}
	return kc.applyUser(c, userName)
}

func (kc kubeconfig) current() (string, string, error) {
	for _, ctx := range kc.Contexts {
		if ctx.Name == kc.CurrentContext {
			return ctx.Context.Cluster, ctx.Context.User, nil
		}
	}
	return "", "", fmt.Errorf("kubeconfig: current-context %q not found", kc.CurrentContext)
}

func (kc kubeconfig) applyCluster(c *Config, cl config.Cluster, name string, e Env) error {
	for _, k := range kc.Clusters {
		if k.Name != name {
			continue
		}
		if k.Cluster.InsecureSkipTLSVerify {
			return errors.New("kubeconfig: insecure-skip-tls-verify is refused")
		}
		if strings.TrimRight(k.Cluster.Server, "/") != strings.TrimRight(cl.Endpoint, "/") {
			return fmt.Errorf("kubeconfig: server %s is not the allowlisted endpoint %s", k.Cluster.Server, cl.Endpoint)
		}
		var caPEM []byte
		if k.Cluster.CertificateAuthorityData != "" {
			b, err := base64.StdEncoding.DecodeString(k.Cluster.CertificateAuthorityData)
			if err != nil {
				return errors.New("kubeconfig: certificate-authority-data is not base64")
			}
			caPEM = b
		}
		roots, err := rootsFrom(e.Secrets.File, k.Cluster.CertificateAuthority, caPEM)
		if err != nil {
			return fmt.Errorf("kubeconfig: %w", err)
		}
		c.TLS.RootCAs = roots
		return nil
	}
	return fmt.Errorf("kubeconfig: cluster %q not found", name)
}

func (kc kubeconfig) applyUser(c *Config, name string) error {
	for _, k := range kc.Users {
		if k.Name == name {
			return k.User.apply(c)
		}
	}
	return fmt.Errorf("kubeconfig: user %q not found", name)
}

func (u kubeUser) apply(c *Config) error {
	switch {
	case u.Exec != nil || u.AuthProvider != nil:
		return fmt.Errorf("%w: kubeconfig exec plugins and auth providers need external programs; use a token or client certificate", ErrUnsupportedAuth)
	case u.Token != "":
		tok := u.Token
		c.Token = func() (string, error) { return tok, nil }
		return nil
	case u.ClientCertificateData != "" && u.ClientKeyData != "":
		cert, err1 := base64.StdEncoding.DecodeString(u.ClientCertificateData)
		key, err2 := base64.StdEncoding.DecodeString(u.ClientKeyData)
		if err1 != nil || err2 != nil {
			return errors.New("kubeconfig: client certificate data is not base64")
		}
		pair, err := tls.X509KeyPair(cert, key)
		if err != nil {
			return fmt.Errorf("kubeconfig: client certificate: %w", err)
		}
		c.TLS.Certificates = []tls.Certificate{pair}
		return nil
	default:
		return errors.New("kubeconfig: the current user has no embedded token or client certificate")
	}
}
