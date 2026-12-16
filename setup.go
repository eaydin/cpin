package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// cmdSetupStatusLine makes cpin status the Claude Code status line, but only
// when no status line is set. An existing one is never changed: the user
// gets a wrapper to add the pin to it instead.
func cmdSetupStatusLine() {
	path := filepath.Join(claudeDir(), "settings.json")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		die("%v", err)
	}
	out, existing, err := addStatusLine(data, statusCommand())
	switch {
	case err != nil:
		die("%s: %v\nAdd this yourself instead:\n  \"statusLine\": { \"type\": \"command\", \"command\": \"cpin status\" }", shortPath(path), err)
	case strings.Contains(existing, "cpin") && strings.Contains(existing, "status"):
		fmt.Printf("the status line already uses cpin status (%s)\n", shortPath(path))
		return
	case existing != "":
		fmt.Printf(`You already have a status line, so cpin left it unchanged:
  %s

To add the pin to it, save this as a script, make it executable, and set it
as the statusLine command in %s:

#!/bin/sh
input=$(cat)
line=$(printf '%%s' "$input" | %s)
pin=$(printf '%%s' "$input" | cpin status --format ' · 📌 %%s')
printf '%%s%%s' "$line" "$pin"
`, existing, shortPath(path), existing)
		return
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
		if err := os.WriteFile(path+".cpin-backup", data, mode); err != nil {
			die("cannot back up %s: %v", shortPath(path), err)
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		die("%v", err)
	}
	tmp := path + ".cpin-tmp"
	if err := os.WriteFile(tmp, out, mode); err != nil {
		die("%v", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		die("%v", err)
	}
	fmt.Printf("status line set to %q in %s\nPinned sessions now show 📌 <name>. Remove the \"statusLine\" entry to turn it off.\n",
		statusCommand(), shortPath(path))
}

// statusCommand is "cpin status" when cpin is on PATH, else the full path,
// since Claude Code may not share the shell's PATH.
func statusCommand() string {
	if _, err := exec.LookPath("cpin"); err == nil {
		return "cpin status"
	}
	exe, err := os.Executable()
	if err != nil {
		return "cpin status"
	}
	if strings.ContainsAny(exe, " '\"") {
		return fmt.Sprintf("%q status", exe)
	}
	return exe + " status"
}

// addStatusLine adds a statusLine entry to settings.json text without
// reformatting the rest of the file. It returns the existing command
// instead when a status line is already set.
func addStatusLine(data []byte, command string) (out []byte, existing string, err error) {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	var cur map[string]json.RawMessage
	if err := json.Unmarshal(data, &cur); err != nil {
		return nil, "", fmt.Errorf("not valid JSON (%v)", err)
	}
	if raw, ok := cur["statusLine"]; ok && string(raw) != "null" {
		var sl struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(raw, &sl)
		if sl.Command == "" {
			sl.Command = string(raw)
		}
		return nil, sl.Command, nil
	}
	if _, ok := cur["statusLine"]; ok {
		return nil, "", fmt.Errorf(`has "statusLine": null`)
	}
	body := bytes.TrimRight(data, " \t\r\n")
	body = body[:len(body)-1] // the closing }
	// Copy: appending must not write into the caller's data, which is backed up.
	trimmed := bytes.Clone(bytes.TrimRight(body, " \t\r\n"))
	cmd, _ := json.Marshal(command)
	entry := fmt.Sprintf("  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": %s\n  }\n}\n", cmd)
	if bytes.HasSuffix(trimmed, []byte("{")) {
		out = append(append(trimmed, '\n'), entry...)
	} else {
		out = append(append(trimmed, ",\n"...), entry...)
	}
	var check struct {
		StatusLine struct{ Command string } `json:"statusLine"`
	}
	if err := json.Unmarshal(out, &check); err != nil || check.StatusLine.Command != command {
		return nil, "", fmt.Errorf("could not add the entry safely")
	}
	return out, "", nil
}
