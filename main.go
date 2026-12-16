// cpin — Claude Code session/agent pin list (SQLite + TUI).
package main

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const usage = `cpin — pin list for Claude Code sessions and agents
  cpin                      interactive list (search, open, edit, unpin)
  cpin <query>              start with a search; an exact name opens directly
  cpin history [query]      browse every past session on this machine and pin them (alias: h)
  cpin add session <name> [--desc ".."] [--tags ".."] [--id ID] [--cwd DIR]
  cpin add agent <name> <agent-name> [--desc ".."] [--tags ".."] [--cwd DIR]
  cpin ls                   print the pins
  cpin rm <name>            unpin (the session itself is kept)
  cpin setup [--force]      install the /pin slash command for Claude Code
  cpin setup --statusline   show 📌 <name> in the status line (only if you have none yet)
  cpin status [--format F]  "📌 <name>" if this session is pinned (optional, for the status line)
  cpin version

Environment:
  CPIN_THEME=light|dark     override automatic background detection
  CPIN_DB=<path>            use another pin database (default: <claude dir>/pins/pins.db)
  CLAUDE_CONFIG_DIR         Claude Code's config folder (default: ~/.claude)`

// version is set at release time: -ldflags "-X main.version=v0.1.0".
var version = "dev"

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "cpin: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "status" {
		cmdStatus(os.Args[2:]) // read-only, runs before openDB so it never creates the DB
		return
	}
	db, err := openDB()
	if err != nil {
		die("cannot open database: %v", err)
	}
	defer db.Close()

	args := os.Args[1:]
	switch {
	case len(args) > 0 && args[0] == "add":
		cmdAdd(db, args[1:])
	case len(args) > 0 && (args[0] == "version" || args[0] == "--version"):
		v := version
		if bi, ok := debug.ReadBuildInfo(); ok && v == "dev" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			v = bi.Main.Version // set by go install
		}
		fmt.Println("cpin", v)
	case len(args) > 0 && args[0] == "setup":
		force, statusLine := false, false
		for _, a := range args[1:] {
			switch a {
			case "--force":
				force = true
			case "--statusline":
				statusLine = true
			default:
				die("usage: cpin setup [--force] | cpin setup --statusline")
			}
		}
		if statusLine {
			cmdSetupStatusLine()
		} else {
			cmdSetup(force)
		}
	case len(args) > 0 && args[0] == "ls":
		cmdLs(db)
	case len(args) > 0 && args[0] == "rm":
		if len(args) < 2 {
			die("usage: cpin rm <name>")
		}
		if err := deletePin(db, args[1]); err != nil {
			die("%v", err)
		}
		fmt.Println("unpinned:", args[1], "(the session itself is kept)")
	case len(args) > 0 && (args[0] == "history" || args[0] == "h"):
		runTUI(db, strings.Join(args[1:], " "), true)
	case len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help"):
		fmt.Println(usage)
	default:
		runTUI(db, strings.Join(args, " "), false)
	}
}

func cmdAdd(db *sql.DB, a []string) {
	if len(a) < 2 {
		die("usage: cpin add session|agent <name> ...")
	}
	p := Pin{Kind: a[0], Name: a[1]}
	a = a[2:]
	if p.Kind == "agent" {
		if len(a) == 0 || strings.HasPrefix(a[0], "--") {
			die("missing agent name")
		}
		p.Ref, a = a[0], a[1:]
	}
	for len(a) > 0 {
		if len(a) < 2 {
			die("missing value for %s", a[0])
		}
		switch a[0] {
		case "--desc":
			p.Desc = a[1]
		case "--tags":
			p.Tags = a[1]
		case "--id":
			p.Ref = a[1]
		case "--cwd":
			p.Cwd = a[1]
		default:
			die("unknown argument: %s", a[0])
		}
		a = a[2:]
	}
	switch p.Kind {
	case "session":
		if p.Ref == "" {
			p.Ref = os.Getenv("CLAUDE_CODE_SESSION_ID")
		}
		if p.Ref == "" {
			die("no session ID (pass --id or run this from inside a Claude session)")
		}
		if p.Cwd == "" {
			p.Cwd = readSessInfo(p.Ref).Cwd
		}
		if p.Cwd == "" {
			die("no transcript found for session %s; pass --cwd", p.Ref)
		}
	case "agent":
		if p.Cwd == "" {
			p.Cwd, _ = os.Getwd()
		}
	default:
		die("type must be 'session' or 'agent'")
	}
	if err := upsertPin(db, p); err != nil {
		die("%v", err)
	}
	fmt.Printf("📌 %s (%s) → %s\n", p.Name, p.Kind, p.Cwd)
}

func cmdLs(db *sql.DB) {
	m, err := newModel(db, "")
	if err != nil {
		die("%v", err)
	}
	for _, i := range m.view {
		p := m.all[i]
		tags := ""
		if p.Tags != "" {
			tags = "  #" + p.Tags
		}
		fmt.Printf("%-22s %-7s %s%s  (%s)\n", p.Name, p.Kind, p.Desc, tags, shortPath(p.Cwd))
	}
}

func runTUI(db *sql.DB, initial string, history bool) {
	pinQuery := initial
	if history {
		pinQuery = ""
	}
	m, err := newModel(db, pinQuery)
	if err != nil {
		die("%v", err)
	}
	// Exact name match: launch directly without the UI.
	if initial != "" && !history {
		for _, p := range m.all {
			if p.Name == initial {
				launch(db, p)
			}
		}
	}
	setTheme()
	var startCmd tea.Cmd
	if history || len(m.all) == 0 {
		m.h.query = initial
		startCmd = m.switchScreen()
		if len(m.all) == 0 {
			m.setStatus("no pins yet — press ^a on a session to pin it", false)
		}
	}
	m.startCmd = startCmd
	final, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	if err != nil {
		die("%v", err)
	}
	if fm, ok := final.(*model); ok && fm.chosen != nil {
		launch(db, *fm.chosen)
	}
}

func launch(db *sql.DB, p Pin) {
	_ = touchPin(db, p.Name)
	db.Close()
	if err := os.Chdir(p.Cwd); err != nil {
		die("folder not found: %s", p.Cwd)
	}
	bin, err := exec.LookPath("claude")
	if err != nil {
		die("claude not found on PATH")
	}
	argv := []string{"claude", "-r", p.Ref}
	if p.Kind == "agent" {
		argv = []string{"claude", "--agent", p.Ref}
	}
	if err := runClaude(bin, argv); err != nil {
		die("cannot start claude: %v", err)
	}
}

// setTheme detects the terminal background before Bubble Tea takes over the
// terminal (querying it later races with key input). CPIN_THEME overrides it.
func setTheme() {
	switch strings.ToLower(os.Getenv("CPIN_THEME")) {
	case "light":
		lipgloss.SetHasDarkBackground(false)
	case "dark":
		lipgloss.SetHasDarkBackground(true)
	default:
		lipgloss.SetHasDarkBackground(lipgloss.HasDarkBackground())
	}
}
