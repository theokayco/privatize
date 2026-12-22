// Command privatize finds data collectors in DNS logs, apps and links.
//
// Free and offline: who, scan, live, report, audit, company, version, update-data, watch.
// CLI Pro: check, sync, scam alerts in watch, live company profiles. Run `privatize --help`.
package main

import (
	"os"

	"github.com/theokayco/privatize/cli/internal/cli"
)

func main() {
	code := cli.Main(os.Args[1:])
	waitIfOwnWindow(os.Args[1:])
	os.Exit(code)
}
