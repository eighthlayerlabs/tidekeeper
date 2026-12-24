package wizard

import (
	"fmt"
	"sort"
	"strings"
)

// Question is one prompt. Set stores the answer; Check rejects bad input
// (re-asked interactively, an error in answer files).
type Question struct {
	Prompt  string
	Help    string
	Default func(*Registry) string
	Check   func(string) error
	Set     func(*Registry, string)
	// When, if set, skips the question unless it returns true.
	When func(*Registry) bool
}

// Extension adds questions and setup steps for one provider (AuthType
// empty) or one provider's authType. Adding a provider or an authType is
// registering an extension; the core does not change.
type Extension interface {
	Provider() string
	AuthType() string
	// Questions asked after the generic ones for that level.
	Questions() []Question
	// Notes are printed with the setup steps (beyond docs/auth).
	Notes(*Registry) []string
}

var extensions = map[string]Extension{}

// Register adds an extension; registering the same level twice panics.
func Register(e Extension) {
	key := e.Provider() + "/" + e.AuthType()
	if _, dup := extensions[key]; dup {
		panic("wizard: duplicate extension " + key)
	}
	extensions[key] = e
}

func extensionFor(provider, authType string) Extension {
	return extensions[provider+"/"+authType]
}

// Providers lists the providers with a registered extension.
func Providers() []string {
	var out []string
	for k, e := range extensions {
		if e.AuthType() == "" {
			out = append(out, strings.TrimSuffix(k, "/"))
		}
	}
	sort.Strings(out)
	return out
}

// provider is the data most provider extensions need; providerExt adapts it.
type provider struct {
	name         string
	endpoint     string // default endpoint, empty when there is none
	endpointHelp string
	repoHelp     string
	needsRepos   bool
	selfHosted   bool
	notes        []string
	extra        []Question
}

type providerExt struct{ p provider }

func (e providerExt) Provider() string         { return e.p.name }
func (e providerExt) AuthType() string         { return "" }
func (e providerExt) Questions() []Question    { return e.p.extra }
func (e providerExt) Notes(*Registry) []string { return e.p.notes }

// authExt is an authType's extension beyond what validation asks.
type authExt struct {
	provider, authType string
	extra              []Question
	notes              []string
}

func (e authExt) Provider() string         { return e.provider }
func (e authExt) AuthType() string         { return e.authType }
func (e authExt) Questions() []Question    { return e.extra }
func (e authExt) Notes(*Registry) []string { return e.notes }

func nonEmpty(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("an answer is required")
	}
	return nil
}
