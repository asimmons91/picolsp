// Command picolsp is the PicoLSP entry point.
//
// Phase 1 implements the version subcommand and flat-code token/character
// counting (`tokens`). The LSP server and cart-aware `check` arrive in Phase
// 2; no-argument execution and `check` remain placeholders.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/asimmons91/picolsp/internal/version"
)

const usage = `usage: picolsp [command]

With no arguments, picolsp runs the PICO-8 language server over stdio (not yet implemented).

Commands:
  version    print the server and supported PICO-8 versions
  tokens     count PICO-8 tokens and characters
  check      report diagnostics (planned)`

func versionLine() string {
	return fmt.Sprintf("picolsp %s (PICO-8 %s)", version.Version, version.PICO8Version)
}

func run(args []string, stdout, stderr io.Writer) int {
	return runIO(args, os.Stdin, stdout, stderr)
}

func runIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "picolsp: the LSP server is not yet implemented (planned for Phase 2); run 'picolsp version' for version information")
		return 1
	}

	cmd := args[0]
	switch cmd {
	case "version", "--version":
		if len(args) != 1 {
			fmt.Fprintf(stderr, "picolsp: unexpected arguments for %s\n", cmd)
			return 1
		}
		fmt.Fprintln(stdout, versionLine())
		return 0
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, usage)
		return 0
	case "tokens":
		return runTokens(args[1:], stdin, stdout, stderr)
	case "check":
		fmt.Fprintln(stderr, "picolsp: 'check' is planned but not yet implemented (arrives in Phase 2)")
		return 1
	default:
		fmt.Fprintf(stderr, "picolsp: unknown command %q\n%s\n", cmd, usage)
		return 1
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
