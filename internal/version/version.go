// Package version holds build and compatibility version metadata for PicoLSP.
package version

// Version is the PicoLSP server SemVer version (without a leading "v").
// It defaults to "dev" and can be set at build time with:
//
//	-ldflags "-X github.com/asimmons91/picolsp/internal/version.Version=0.6.0"
var Version = "dev"

// PICO8Version is the PICO-8 release targeted by this build.
const PICO8Version = "0.2.7"

// SUPPORTED_PICO8 is the documented alias for PICO8Version (single source of
// truth for the supported PICO-8 release).
const SUPPORTED_PICO8 = PICO8Version

// BudgetProtocolVersion is the custom budget protocol version implemented by
// this server.
const BudgetProtocolVersion = 1

// BudgetProtocolVersions returns the supported custom budget protocol
// versions in ascending order.
func BudgetProtocolVersions() []int {
	return []int{BudgetProtocolVersion}
}

// EditingProtocolVersion is the optional smart-Enter helper protocol version.
const EditingProtocolVersion = 1

// EditingProtocolVersions returns the supported editing protocol versions in
// ascending order.
func EditingProtocolVersions() []int {
	return []int{EditingProtocolVersion}
}
