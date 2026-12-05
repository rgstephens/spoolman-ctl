// Command spoolctl adds filament orders to Spoolman.
package main

import (
	"os"

	"github.com/rgstephens/spoolman-ctl/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
