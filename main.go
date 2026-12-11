package main

import (
	"os"

	"github.com/whaaaley/tmux-claude-tabs/tabs"
)

func main() {
	os.Exit(tabs.Run(os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr))
}
