package main

import (
	"os"

	command "github.com/griffinclark/vbear/internal/cli"
)

var version = "dev"

func main() { os.Exit(command.New(version, os.Stdin, os.Stdout, os.Stderr).Run(os.Args[1:])) }
