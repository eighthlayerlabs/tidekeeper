// Package docs embeds the documentation that binaries render: the
// authentication guides, shown by the init wizard as the setup steps for
// the chosen provider and authType (one source for docs/auth and the
// wizard, spec 5.12).
package docs

import "embed"

// Auth holds docs/auth/<provider>/<authType>.md.
//
//go:embed auth
var Auth embed.FS
