package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

func TestExtraSubcommands(t *testing.T) {
	var got []string
	b := Binary{Name: "tk", Providers: []string{"oci"}, Extra: map[string]Extra{"init": {
		Summary: "assistant",
		Run: func(args []string, stdin io.Reader, stdout, _ io.Writer) int {
			in, _ := io.ReadAll(stdin)
			got = append(args, string(in))
			_, _ = io.WriteString(stdout, "ran")
			return 7
		},
	}}}
	var out bytes.Buffer
	rt := Runtime{Stdin: strings.NewReader("answers"), Stdout: &out, Stderr: &out}
	if code := RunWith(b, []string{"init", "-x"}, rt); code != 7 || strings.Join(got, ",") != "-x,answers" {
		t.Errorf("dispatch: %d %v", code, got)
	}
	out.Reset()
	RunWith(b, []string{"help"}, rt)
	if !strings.Contains(out.String(), "  init      assistant") {
		t.Errorf("usage lists the extra subcommand:\n%s", out.String())
	}
	out.Reset()
	if code := RunWith(Binary{Name: "tk"}, []string{"init"}, rt); code != ExitUsage {
		t.Errorf("binaries without it reject init: %d", code)
	}
}

// TestSecretsAreRedactedFromLogs: a secret value read through newResolver
// never appears in a log line, in attributes or in the message.
func TestSecretsAreRedactedFromLogs(t *testing.T) {
	var logs bytes.Buffer
	rt := Runtime{Stderr: &logs, LookupEnv: func(k string) (string, bool) { return "s3cr3t-value-123", k == "PW" }}
	log, err := newLogger(common{logFormat: "json", logLevel: "info"}, rt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newResolver(rt, "").Secret(config.SecretRef{Env: "PW"}); err != nil {
		t.Fatal(err)
	}
	log.Info("failed with s3cr3t-value-123", "error.message", "auth s3cr3t-value-123 rejected")
	if strings.Contains(logs.String(), "s3cr3t-value-123") || !strings.Contains(logs.String(), "[REDACTED]") {
		t.Errorf("secret in logs: %s", logs.String())
	}
}
