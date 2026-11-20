// Command retyc-desktop is the desktop client for the Retyc platform.
package main

import (
	"flag"
	"fmt"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
)

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(buildinfo.Version)

		return
	}

	fmt.Println("retyc-desktop: not implemented yet")
}
