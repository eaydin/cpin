package main

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "ctrl+d":
		return tea.KeyMsg{Type: tea.KeyCtrlD}
	case "ctrl+e":
		return tea.KeyMsg{Type: tea.KeyCtrlE}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func setup(t *testing.T) *model {
	t.Setenv("CPIN_DB", filepath.Join(t.TempDir(), "t.db"))
	db, err := openDB()
	if err != nil {
		t.Fatal(err)
	}
	// Close before the temp dir is removed: Windows cannot delete an open file.
	t.Cleanup(func() { db.Close() })
	for _, p := range []Pin{
		{Name: "q3-report", Kind: "session", Ref: "x1", Cwd: "/tmp", Desc: "Kundenübersicht for the İstanbul office", Tags: "report,finance"},
		{Name: "api-logs", Kind: "session", Ref: "x2", Cwd: "/tmp", Desc: "API log review"},
		{Name: "researcher", Kind: "agent", Ref: "web-research", Cwd: "/tmp", Desc: "Web research"},
	} {
		if err := upsertPin(db, p); err != nil {
			t.Fatal(err)
		}
	}
	m, err := newModel(db, "")
	if err != nil {
		t.Fatal(err)
	}
	m.Update(tea.WindowSizeMsg{Width: 130, Height: 16})
	return m
}

func send(m *model, keys ...string) {
	for _, k := range keys {
		for _, r := range splitKey(k) {
			m.Update(key(r))
		}
	}
}

// splitKey sends plain text letter by letter and special keys as they are.
func splitKey(k string) []string {
	switch k {
	case "down", "enter", "tab", "esc", "ctrl+d", "ctrl+e":
		return []string{k}
	}
	return strings.Split(k, "")
}

func TestFilterIgnoresCaseAndAccents(t *testing.T) {
	for _, q := range []string{"ubersicht", "istanbul", "KUNDEN"} {
		m := setup(t)
		send(m, q)
		if len(m.view) != 1 || m.current().Name != "q3-report" {
			t.Fatalf("%q should find q3-report, found %d", q, len(m.view))
		}
	}
	m := setup(t)
	send(m, "ubersicht", "esc")
	if len(m.view) != 3 {
		t.Fatal("esc should clear the search")
	}
}

func TestKindTabAndEnter(t *testing.T) {
	m := setup(t)
	send(m, "tab", "tab") // agents only
	if len(m.view) != 1 || m.current().Kind != "agent" {
		t.Fatal("tab twice should show only agents")
	}
	send(m, "enter")
	if m.chosen == nil || m.chosen.Ref != "web-research" {
		t.Fatal("enter should choose the row")
	}
}

func TestUnpinAndEdit(t *testing.T) {
	m := setup(t)
	send(m, "api", "ctrl+d")
	if !strings.Contains(m.View(), "Unpin “") {
		t.Fatal("should ask for confirmation")
	}
	send(m, "y")
	if len(m.all) != 2 {
		t.Fatalf("pin should be removed, %d left", len(m.all))
	}
	send(m, "esc", "research", "ctrl+e", "tab")
	send(m, " notes") // append to the description
	send(m, "enter")
	if m.current() == nil || m.current().Desc != "Web research notes" {
		t.Fatalf("edit should be saved: %+v", m.current())
	}
}

func TestRenderNarrow(t *testing.T) {
	m := setup(t)
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 14})
	for _, l := range strings.Split(m.View(), "\n") {
		if w := len([]rune(stripANSI(l))); w > 75 && !strings.Contains(l, "↑↓") {
			t.Errorf("line overflows (%d): %q", w, stripANSI(l))
		}
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Q3 Report: İstanbul Office": "q3-report-istanbul-office",
		"   ":                        "session",
		"Übersicht / Café notes":     "ubersicht-cafe-notes",
	}
	for in, want := range cases {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == 0x1b:
			in = true
		case in && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'):
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}
