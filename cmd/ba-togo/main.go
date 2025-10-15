package main

import (
	"os"

	"github.com/arisu-archive/bluearchive-togo/internal/command/root"
)

var Version = "0.0.1"

func main() {
	root.Execute(Version, os.Exit, os.Stdin, os.Stdout, os.Stderr, os.Args[1:])
}
