package main

import (
	"os"

	"github.com/rocketonthemoon/weft/internal/tools"
)

// passTools is weft-core as an agent starts it: it only passes the agent's messages on to the weft that is open.
func passTools() error {
	return tools.Bridge(os.Stdin, os.Stdout, os.Getenv("WEFT_TOOLS"), os.Getenv("WEFT_TOOLS_KEY"))
}
