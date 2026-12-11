package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Pin struct {
	Name, Kind, Ref, Cwd, Desc, Tags string
	Created, LastUsed                time.Time
	Uses                             int
}

// claudeDir is Claude Code's config folder: $CLAUDE_CONFIG_DIR, or ~/.claude.
func claudeDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func dbPath() string {
	if p := os.Getenv("CPIN_DB"); p != "" {
		return p
	}
	return filepath.Join(claudeDir(), "pins", "pins.db")
}

func openDB() (*sql.DB, error) {
	p := dbPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", p)
	if err != nil {
		return nil, err
	}
	// Bump cacheVersion when transcript parsing changes, so old cache rows are re-read.
	defer func() {
		var v int
		_ = db.QueryRow(`PRAGMA user_version`).Scan(&v)
		if v < cacheVersion {
			_, _ = db.Exec(`DELETE FROM session_cache`)
			_, _ = db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, cacheVersion))
		}
	}()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS pins(
  name TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK(kind IN ('session','agent')),
  ref TEXT NOT NULL,
  cwd TEXT NOT NULL,
  description TEXT DEFAULT '',
  tags TEXT DEFAULT '',
  created_at TEXT DEFAULT (datetime('now','localtime')),
  last_used_at TEXT,
  use_count INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS session_cache(
  id TEXT PRIMARY KEY,
  path TEXT NOT NULL,
  mtime INTEGER NOT NULL,       -- unix nanoseconds; a changed file is re-read
  size INTEGER NOT NULL,
  cwd TEXT DEFAULT '',
  custom_title TEXT DEFAULT '',
  ai_title TEXT DEFAULT '',
  first_prompt TEXT DEFAULT '',
  last_prompt TEXT DEFAULT '')`)
	return db, err
}

const cacheVersion = 1

const tsLayout = "2006-01-02 15:04:05"

func parseTS(s sql.NullString) time.Time {
	if !s.Valid {
		return time.Time{}
	}
	t, _ := time.ParseInLocation(tsLayout, s.String, time.Local)
	return t
}

func loadPins(db *sql.DB) ([]Pin, error) {
	rows, err := db.Query(`SELECT name,kind,ref,cwd,COALESCE(description,''),COALESCE(tags,''),
	  created_at,last_used_at,COALESCE(use_count,0) FROM pins`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pin
	for rows.Next() {
		var p Pin
		var c, l sql.NullString
		if err := rows.Scan(&p.Name, &p.Kind, &p.Ref, &p.Cwd, &p.Desc, &p.Tags, &c, &l, &p.Uses); err != nil {
			return nil, err
		}
		p.Created, p.LastUsed = parseTS(c), parseTS(l)
		out = append(out, p)
	}
	return out, rows.Err()
}

func upsertPin(db *sql.DB, p Pin) error {
	_, err := db.Exec(`INSERT INTO pins(name,kind,ref,cwd,description,tags) VALUES(?,?,?,?,?,?)
	  ON CONFLICT(name) DO UPDATE SET kind=excluded.kind, ref=excluded.ref, cwd=excluded.cwd,
	  description=excluded.description, tags=excluded.tags`,
		p.Name, p.Kind, p.Ref, p.Cwd, p.Desc, p.Tags)
	return err
}

func updatePin(db *sql.DB, oldName, name, desc, tags string) error {
	_, err := db.Exec(`UPDATE pins SET name=?, description=?, tags=? WHERE name=?`, name, desc, tags, oldName)
	return err
}

func deletePin(db *sql.DB, name string) error {
	_, err := db.Exec(`DELETE FROM pins WHERE name=?`, name)
	return err
}

func touchPin(db *sql.DB, name string) error {
	_, err := db.Exec(`UPDATE pins SET last_used_at=datetime('now','localtime'), use_count=use_count+1 WHERE name=?`, name)
	return err
}

// ---- Claude transcript bilgisi ----

type sessInfo struct {
	Path        string
	Exists      bool
	ModTime     time.Time
	Size        int64
	FirstPrompt string
	Cwd         string
}

func transcriptPath(id string) string {
	m, _ := filepath.Glob(filepath.Join(claudeDir(), "projects", "*", id+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

func readSessInfo(id string) sessInfo {
	si := sessInfo{Path: transcriptPath(id)}
	if si.Path == "" {
		return si
	}
	st, err := os.Stat(si.Path)
	if err != nil {
		return si
	}
	si.Exists, si.ModTime, si.Size = true, st.ModTime(), st.Size()
	f, err := os.Open(si.Path)
	if err != nil {
		return si
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for i := 0; i < 400 && (si.FirstPrompt == "" || si.Cwd == ""); i++ {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type    string `json:"type"`
				Cwd     string `json:"cwd"`
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &e) == nil {
				if si.Cwd == "" && e.Cwd != "" {
					si.Cwd = e.Cwd
				}
				if si.FirstPrompt == "" && e.Type == "user" {
					if t := userText(e.Message.Content); t != "" {
						si.FirstPrompt = t
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	return si
}

func userText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &parts) != nil {
			return ""
		}
		for _, p := range parts {
			if p.Type == "text" {
				s += p.Text + " "
			}
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || strings.HasPrefix(s, "<") || // command or system message
		strings.HasPrefix(s, "This session is being continued from a previous conversation") {
		return ""
	}
	return s
}
