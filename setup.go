package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed commands/pin.md
var pinCommand []byte

// cmdSetup installs the /pin slash command into Claude Code.
func cmdSetup(force bool) {
	dst := filepath.Join(claudeDir(), "commands", "pin.md")
	if _, err := os.Stat(dst); err == nil && !force {
		fmt.Printf("/pin is already installed at %s (use --force to replace it)\n", shortPath(dst))
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		die("%v", err)
	}
	if err := os.WriteFile(dst, pinCommand, 0o644); err != nil {
		die("%v", err)
	}
	fmt.Printf("installed /pin → %s\nType /pin inside any Claude Code session to pin it.\n", shortPath(dst))
}
