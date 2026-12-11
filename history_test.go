package main

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func ctrl(t tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: t} }

// Runs against this machine's real sessions (read-only) with a throwaway pin
// database: CPIN_REAL=1 CPIN_REAL_QUERY="words to find" go test -run Real -v
func TestHistoryRealSessions(t *testing.T) {
	q := os.Getenv("CPIN_REAL_QUERY")
	if q == "" {
		q = "test"
	}
	if os.Getenv("CPIN_REAL") == "" {
		t.Skip("set CPIN_REAL=1 to run against this machine's sessions")
	}
	m := setup(t)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 24})

	t0 := time.Now()
	cold, _ := scanSessions(m.db)
	t1 := time.Now()
	warm, _ := scanSessions(m.db)
	t.Logf("sessions: %d · cold scan %v · cached scan %v", len(cold), t1.Sub(t0), time.Since(t1))
	if len(warm) != len(cold) {
		t.Fatal("cache changed the list")
	}

	m.Update(ctrl(tea.KeyCtrlR))
	m.Update(sessionsLoadedMsg{list: warm})
	send(m, q)
	t.Logf("title filter %q → %d", q, len(m.h.idx))

	t2 := time.Now()
	m.Update(deepDoneMsg{query: q, hits: deepSearch(m.h.all, q)})
	t.Logf("content search took %v", time.Since(t2))
	t.Log("\n" + stripANSI(m.View()))

	m.Update(ctrl(tea.KeyCtrlA))
	t.Log("\n" + stripANSI(m.View()))
	m.Update(ctrl(tea.KeyEnter))
	if !strings.Contains(m.status, "pinned as") {
		t.Fatalf("pin failed: %s", m.status)
	}
	t.Log("\n" + stripANSI(m.View()))
	m.Update(ctrl(tea.KeyCtrlR))
	t.Log("\n" + stripANSI(m.View()))
}
