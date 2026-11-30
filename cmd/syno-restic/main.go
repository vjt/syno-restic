// Command syno-restic is the engine of the syno-restic DSM package: the package's API and the command
// that DSM Task Scheduler's root tasks run. Milestone 0: version, and a probe API.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is set at build time: -ldflags "-X main.version=<VERSION>".
var version = "dev"

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Fprintln(stdout, version)
		return 0
	}
	if len(args) == 1 && args[0] == "api" {
		return api(os.Getenv, stdout)
	}
	fmt.Fprintln(stderr, "usage: syno-restic version|api")
	return 2
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
