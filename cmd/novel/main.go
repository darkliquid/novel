package main

import (
	"os"

	"github.com/darkliquid/novel-mcp/cmd/novel/commands"
)

func main() {
	if err := commands.Execute(); err != nil {
		os.Exit(1)
	}
}
