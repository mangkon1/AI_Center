package main

import (
	"os"

	"github.com/mangkon1/AI_Center/internal/cli"
)

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "1.2.0"

func main() {
	enableUTF8Console()
	os.Exit(cli.Run(os.Args[1:], version))
}
