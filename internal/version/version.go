// Package version contains build information for shadowspray. For release
// builds the values are injected at build time through -ldflags (see the
// Makefile). For plain/dev builds (no ldflags), Version falls back to the
// embedded VERSION file (the repo's authoritative version) with a "-dev"
// suffix, so a local build still reports a meaningful version.
package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var embeddedVersion string

var (
	// Version contains the current version of shadowspray.
	Version = "dev"
	// GitHash contains the git commit hash at build time.
	GitHash = "dev"
	// GoBuildEnv contains the Go build environment information.
	GoBuildEnv = "dev"
	// GoBuildTime contains the build timestamp.
	GoBuildTime = "dev"
)

func init() {
	// Only when ldflags did not inject a real version (Version is still the
	// "dev" sentinel) do we derive it from the embedded VERSION file. A real
	// release build overrides Version via -ldflags and keeps that value.
	if Version == "dev" {
		if v := strings.TrimSpace(embeddedVersion); v != "" {
			Version = v + "-dev"
		}
	}
}
