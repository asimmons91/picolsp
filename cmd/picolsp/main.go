// Command picolsp is the PicoLSP entry point: a PICO-8 LSP server over stdio
// (or the TCP debug listener), plus version, tokens, check, and format commands.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/asimmons91/picolsp/internal/version"
)

const usage = `usage: picolsp [command]

With no arguments (or --stdio), picolsp runs the PICO-8 language server over stdio.

Commands:
  version    print the server and supported PICO-8 versions (--json for machine-readable output)
  tokens     count PICO-8 tokens and characters
  check      report diagnostics
  format     format PICO-8 carts and Lua files

Server options:
  --stdio                         serve LSP over stdio (default)
  --log-level error|warn|info|debug
  --log-file <path>
  --tcp <host:port>               debug TCP listener (one session per connection)`

type versionJSON struct {
	SchemaVersion          int    `json:"schemaVersion"`
	ServerVersion          string `json:"serverVersion"`
	Pico8Version           string `json:"pico8Version"`
	BudgetProtocolVersions []int  `json:"budgetProtocolVersions"`
}

func versionLine() string {
	return fmt.Sprintf("picolsp %s (PICO-8 %s)", version.Version, version.PICO8Version)
}

func run(args []string, stdout, stderr io.Writer) int {
	return runIO(args, os.Stdin, stdout, stderr)
}

func runIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runServer(nil, stdin, stdout, stderr)
	}
	cmd := args[0]
	switch cmd {
	case "version", "--version":
		if len(args) == 2 && args[1] == "--json" {
			enc := json.NewEncoder(stdout)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(versionJSON{
				SchemaVersion:          1,
				ServerVersion:          version.Version,
				Pico8Version:           version.PICO8Version,
				BudgetProtocolVersions: version.BudgetProtocolVersions(),
			}); err != nil {
				fmt.Fprintf(stderr, "picolsp: %v\n", err)
				return 1
			}
			return 0
		}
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
		return runCheck(args[1:], stdin, stdout, stderr)
	case "format":
		return runFormat(args[1:], stdin, stdout, stderr)
	default:
		if cmd == "--stdio" || cmd == "--log-level" || cmd == "--log-file" || cmd == "--tcp" ||
			len(cmd) > 0 && cmd[0] == '-' {
			return runServer(args, stdin, stdout, stderr)
		}
		fmt.Fprintf(stderr, "picolsp: unknown command %q\n%s\n", cmd, usage)
		return 1
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
