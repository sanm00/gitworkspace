package main

import (
	"os"

	"github.com/sanm00/gitworkspace/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:])) }
