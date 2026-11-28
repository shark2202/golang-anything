package main

import (
	"os"

	"golang-anything/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
