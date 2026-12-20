// Command privatize names the companies your house talks to.
//
// Free and offline: who, scan, report, audit, company, version, update-data, watch.
// CLI Pro: check, sync, scam alerts in watch, live company profiles. Run `privatize --help`.
package main

import (
	"os"

	"github.com/theokayco/privatize/cli/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:])) }
