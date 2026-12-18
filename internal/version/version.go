// Package version holds build and compatibility version metadata for PicoLSP.
package version

// Version is the PicoLSP server SemVer version (without a leading "v").
// It defaults to "dev" and can be set at build time with:
//
//	-ldflags "-X github.com/asimmons91/picolsp/internal/version.Version=0.3.0"
var Version = "dev"

// PICO8Version is the PICO-8 release targeted by this build.
const PICO8Version = "0.2.7"
