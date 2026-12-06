// Command fradar is an agent-friendly CLI for a freebie-radar (资源雷达) instance.
package main

import (
	"os"

	"github.com/noir017/freebie-radar-agent/internal/cli"
)

var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	v := version
	if commit != "" {
		v += " (" + commit
		if date != "" {
			v += ", " + date
		}
		v += ")"
	}
	cli.Version = v
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
