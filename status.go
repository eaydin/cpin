package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const statusUsage = `usage: cpin status [--session ID] [--format FMT]
  Prints "📌 <pin name>" when the session is pinned, and nothing otherwise.
  Meant for Claude Code's status line: the session ID comes from --session, else the
  JSON on stdin, else $CLAUDE_CODE_SESSION_ID.
  --format FMT   output with %s for the pin name (default "📌 %s")`

// cmdStatus is for Claude Code's statusLine command. It never creates or
// writes the database and stays silent on errors, so a status line built on
// it shows nothing instead of an error.
func cmdStatus(a []string) {
	format, sid := "📌 %s", ""
	for i := 0; i < len(a); i++ {
		switch a[i] {
		case "--session", "--format":
			if i+1 >= len(a) {
				die("%s needs a value\n%s", a[i], statusUsage)
			}
			if a[i] == "--session" {
				sid = a[i+1]
			} else {
				format = a[i+1]
			}
			i++
		case "-h", "--help":
			os.Stdout.WriteString(statusUsage + "\n")
			return
		default:
			die("unknown option %q\n%s", a[i], statusUsage)
		}
	}
	if sid == "" {
		sid = sessionFromStdin(os.Stdin)
	}
	if sid == "" {
		sid = os.Getenv("CLAUDE_CODE_SESSION_ID")
	}
	if name := pinForSession(dbPath(), sid); name != "" {
		fmt.Print(strings.ReplaceAll(format, "%s", name))
	}
}

// sessionFromStdin reads Claude Code's status line JSON when stdin is piped.
func sessionFromStdin(f *os.File) string {
	if st, err := f.Stat(); err != nil || st.Mode()&os.ModeCharDevice != 0 {
		return ""
	}
	var in struct {
		SessionID string `json:"session_id"`
	}
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	_ = json.Unmarshal(b, &in)
	return in.SessionID
}

// pinForSession returns the name of the pin for a session, or "". It opens
// the database read-only and does not create it.
func pinForSession(path, sid string) string {
	if sid == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	esc := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")
	db, err := sql.Open("sqlite", "file:"+esc.Replace(filepath.ToSlash(path))+"?mode=ro&_pragma=busy_timeout(200)")
	if err != nil {
		return ""
	}
	defer db.Close()
	var name string
	_ = db.QueryRow(`SELECT name FROM pins WHERE kind='session' AND ref=? ORDER BY last_used_at DESC LIMIT 1`, sid).Scan(&name)
	return name
}
