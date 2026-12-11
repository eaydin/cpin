package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Session is one Claude Code conversation found on disk.
type Session struct {
	ID, Path, Cwd                                 string
	CustomTitle, AITitle, FirstPrompt, LastPrompt string
	ModTime                                       time.Time
	Size                                          int64
	folded                                        []field // search fields, built on first use
}

func (s Session) Title() string {
	switch {
	case s.CustomTitle != "":
		return s.CustomTitle
	case s.AITitle != "":
		return s.AITitle
	case s.FirstPrompt != "":
		return s.FirstPrompt
	}
	return "(untitled)"
}

// fields are what the history search looks at, folded once and cached.
func (s *Session) fields() []field {
	if s.folded == nil {
		s.folded = []field{{fold(s.CustomTitle), 3}, {fold(s.AITitle), 3}, {fold(s.FirstPrompt), 1}, {fold(s.LastPrompt), 1},
			{fold(s.Cwd), 1}, {s.ID, 1}}
	}
	return s.folded
}

type cacheRow struct {
	mtime, size int64
	s           Session
}

// scanSessions lists every transcript under ~/.claude/projects. Files whose
// mtime and size match the cache are not read again.
func scanSessions(db *sql.DB) ([]Session, error) {
	files, _ := filepath.Glob(filepath.Join(claudeDir(), "projects", "*", "*.jsonl"))

	cache := map[string]cacheRow{}
	rows, err := db.Query(`SELECT id,path,mtime,size,cwd,custom_title,ai_title,first_prompt,last_prompt FROM session_cache`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r cacheRow
		if err := rows.Scan(&r.s.ID, &r.s.Path, &r.mtime, &r.size, &r.s.Cwd, &r.s.CustomTitle,
			&r.s.AITitle, &r.s.FirstPrompt, &r.s.LastPrompt); err == nil {
			cache[r.s.Path] = r
		}
	}
	rows.Close()

	out := make([]Session, len(files))
	fresh := make([]bool, len(files))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		if c, ok := cache[f]; ok && c.mtime == st.ModTime().UnixNano() && c.size == st.Size() {
			c.s.ModTime, c.s.Size = st.ModTime(), st.Size()
			out[i] = c.s
			continue
		}
		wg.Add(1)
		go func(i int, f string, st os.FileInfo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			s := parseTranscript(f)
			s.ModTime, s.Size = st.ModTime(), st.Size()
			out[i], fresh[i] = s, true
		}(i, f, st)
	}
	wg.Wait()

	tx, err := db.Begin()
	if err == nil {
		for i, s := range out {
			if fresh[i] {
				_, _ = tx.Exec(`INSERT OR REPLACE INTO session_cache VALUES(?,?,?,?,?,?,?,?,?)`,
					s.ID, s.Path, s.ModTime.UnixNano(), s.Size, s.Cwd, s.CustomTitle, s.AITitle, s.FirstPrompt, s.LastPrompt)
			}
		}
		_ = tx.Commit()
	}

	var list []Session
	for _, s := range out {
		// Skip empty transcripts and ones we cannot resume (no folder known).
		if s.ID == "" || s.Cwd == "" || (s.FirstPrompt == "" && s.CustomTitle == "" && s.AITitle == "") {
			continue
		}
		list = append(list, s)
	}
	sort.Slice(list, func(a, b int) bool { return list[a].ModTime.After(list[b].ModTime) })
	return list, nil
}

var (
	kCwd    = []byte(`"cwd":"`)
	kUser   = []byte(`"type":"user"`)
	kCustom = []byte(`"type":"custom-title"`)
	kAI     = []byte(`"type":"ai-title"`)
	kLast   = []byte(`"type":"last-prompt"`)
)

func parseTranscript(path string) Session {
	s := Session{Path: path, ID: strings.TrimSuffix(filepath.Base(path), ".jsonl")}
	f, err := os.Open(path)
	if err != nil {
		return s
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			parseLine(&s, line)
		}
		if err != nil {
			break
		}
	}
	return s
}

func parseLine(s *Session, line []byte) {
	interesting := (s.Cwd == "" && bytes.Contains(line, kCwd)) ||
		(s.FirstPrompt == "" && bytes.Contains(line, kUser)) ||
		bytes.Contains(line, kCustom) || bytes.Contains(line, kAI) || bytes.Contains(line, kLast)
	if !interesting {
		return
	}
	var e struct {
		Type        string `json:"type"`
		Cwd         string `json:"cwd"`
		CustomTitle string `json:"customTitle"`
		AITitle     string `json:"aiTitle"`
		LastPrompt  string `json:"lastPrompt"`
		Message     struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	if s.Cwd == "" && e.Cwd != "" {
		s.Cwd = e.Cwd
	}
	switch e.Type {
	case "user":
		if s.FirstPrompt == "" {
			s.FirstPrompt = clip(userText(e.Message.Content), 400)
		}
	case "custom-title":
		s.CustomTitle = e.CustomTitle
	case "ai-title":
		s.AITitle = e.AITitle
	case "last-prompt":
		s.LastPrompt = clip(strings.Join(strings.Fields(e.LastPrompt), " "), 400)
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// deepSearch counts, per session, the conversation lines that mention each
// term. A session matches only if every term occurs; its score is the total.
func deepSearch(sessions []Session, query string) map[string]int {
	var terms [][]byte
	for _, t := range strings.Fields(strings.ToLower(query)) {
		terms = append(terms, []byte(t))
	}
	hits := map[string]int{}
	if len(terms) == 0 {
		return hits
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for _, s := range sessions {
		wg.Add(1)
		go func(s Session) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			f, err := os.Open(s.Path)
			if err != nil {
				return
			}
			defer f.Close()
			counts := make([]int, len(terms))
			r := bufio.NewReaderSize(f, 1<<20)
			for {
				line, err := r.ReadBytes('\n')
				if len(line) > 0 && (bytes.Contains(line, kUser) || bytes.Contains(line, []byte(`"type":"assistant"`))) {
					low := bytes.ToLower(line)
					for i, t := range terms {
						if bytes.Contains(low, t) {
							counts[i]++
						}
					}
				}
				if err != nil {
					break
				}
			}
			total := 0
			for _, c := range counts {
				if c == 0 {
					return
				}
				total += c
			}
			mu.Lock()
			hits[s.ID] = total
			mu.Unlock()
		}(s)
	}
	wg.Wait()
	return hits
}
