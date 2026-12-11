//go:build !windows

package main

import (
	"os"
	"syscall"
)

// runClaude replaces this process with claude, so the session owns the
// terminal directly and exiting it returns straight to the shell.
func runClaude(bin string, argv []string) error {
	return syscall.Exec(bin, argv, os.Environ())
}
