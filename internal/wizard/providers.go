package wizard

// The built-in extensions: one per provider, and one per authType that
// needs more than what validation already asks (parameters, secrets and a
// user name come from validate.AuthNeeds).

var infos = map[string]provider{}

func registerProvider(p provider) {
	infos[p.name] = p
	Register(providerExt{p})
}

func init() {
	registerProvider(provider{
		name: "acr", endpointHelp: "<name>.azurecr.io", repoHelp: "team/web",
		notes: []string{"Locked (deleteEnabled: false) manifests are never deleted."},
	})
	registerProvider(provider{
		name: "ecr", endpointHelp: "<account>.dkr.ecr.<region>.amazonaws.com", repoHelp: "team-a/api",
		notes: []string{"Removing an image's last tag deletes it in ECR: untag only removes surplus tags."},
	})
	registerProvider(provider{
		name: "gar", endpointHelp: "<location>-docker.pkg.dev, or gcr.io / eu.gcr.io / us.gcr.io / asia.gcr.io",
		repoHelp: "<project>/<repository>/<image> (gcr.io: <project>/<image>)", needsRepos: true,
	})
	registerProvider(provider{
		name: "ghcr", endpoint: "ghcr.io", endpointHelp: "ghcr.io", repoHelp: "<owner>/<package>", needsRepos: true,
		notes: []string{"GHCR cannot remove a single tag; deleted versions can be restored for 30 days."},
	})
	registerProvider(provider{
		name: "dockerhub", endpoint: "docker.io", endpointHelp: "docker.io", repoHelp: "<namespace>/<name>", needsRepos: true,
		notes: []string{"Docker Hub refuses to delete a manifest still referenced by a tag; deletion cannot be undone."},
	})
	registerProvider(provider{
		name: "digitalocean", endpoint: "registry.digitalocean.com", endpointHelp: "registry.digitalocean.com",
		repoHelp: "<registry>/<repository>",
		notes:    []string{"Space comes back only with DigitalOcean's garbage collection, which tidekeeper never starts."},
	})
	registerProvider(provider{
		name: "harbor", endpointHelp: "harbor.example.com[:port], or <id>.<cluster>.<region>.container-registry.ovh.net (OVHcloud)",
		repoHelp: "<project>/<name>", selfHosted: true,
		notes: []string{"Space comes back only with Harbor's garbage collection; immutable tags are protected."},
	})
	registerProvider(provider{
		name: "oci", endpointHelp: "registry.example.com[:port]", repoHelp: "team/web", selfHosted: true,
	})

	Register(authExt{
		provider: "dockerhub", authType: "static-token",
		extra: []Question{
			{
				Prompt: "Docker Hub organization (organization access token), or empty for a personal access token",
				Set: func(r *Registry, v string) {
					if v != "" {
						setParam(r, "organization", v)
					}
				},
			},
			{
				Prompt: "Docker Hub username (owner of the personal access token)",
				Check:  nonEmpty, When: func(r *Registry) bool { return r.Auth.Params["organization"] == "" },
				Set: func(r *Registry, v string) { setParam(r, "username", v) },
			},
		},
	})
}

func setParam(r *Registry, k, v string) {
	if r.Auth.Params == nil {
		r.Auth.Params = map[string]string{}
	}
	r.Auth.Params[k] = v
}
