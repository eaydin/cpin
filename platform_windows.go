//go:build windows

package main

import (
	"os"
	"os/exec"
)

// runClaude starts claude in this console and exits with its exit code:
// Windows has no exec that replaces the running process.
func runClaude(bin string, argv []string) error {
	c := exec.Command(bin, argv[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := c.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		os.Exit(ee.ExitCode())
	}
	if err == nil {
		os.Exit(0)
	}
	return err
}
