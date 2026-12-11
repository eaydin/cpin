package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

const (
	screenPins = iota
	screenHistory
)

type histState struct {
	all       []Session
	idx       []int
	cursor    int
	offset    int
	query     string // filter text kept while the other screen is shown
	loaded    bool
	loading   bool
	deep      map[string]int // content-search hits; nil when not searching contents
	deepQuery string
	searching bool
}

type sessionsLoadedMsg struct {
	list []Session
	err  error
}

type deepDoneMsg struct {
	query string
	hits  map[string]int
}

func (m *model) loadSessionsCmd() tea.Cmd {
	m.h.loading = true
	db := m.db
	return func() tea.Msg {
		l, err := scanSessions(db)
		return sessionsLoadedMsg{l, err}
	}
}

func (m *model) deepSearchCmd(q string) tea.Cmd {
	m.h.searching = true
	all := m.h.all
	return func() tea.Msg { return deepDoneMsg{q, deepSearch(all, q)} }
}

// switchScreen flips between the pin list and history, keeping each filter.
func (m *model) switchScreen() tea.Cmd {
	if m.screen == screenPins {
		m.pinsQuery = m.filter.Value()
		m.screen = screenHistory
		m.filter.SetValue(m.h.query)
		m.filter.Placeholder = "search titles and folders… (^f searches contents)"
		m.applyHistory()
		if !m.h.loaded && !m.h.loading {
			return m.loadSessionsCmd()
		}
		return nil
	}
	m.h.query = m.filter.Value()
	m.screen = screenPins
	m.filter.SetValue(m.pinsQuery)
	m.filter.Placeholder = "type to search…"
	m.apply()
	return nil
}

func (m *model) pinnedBy() map[string]string {
	out := map[string]string{}
	for _, p := range m.all {
		if p.Kind == "session" {
			out[p.Ref] = p.Name
		}
	}
	return out
}

func (m *model) applyHistory() {
	m.h.idx = m.h.idx[:0]
	if m.h.deep != nil {
		for i, s := range m.h.all {
			if m.h.deep[s.ID] > 0 {
				m.h.idx = append(m.h.idx, i)
			}
		}
		sort.SliceStable(m.h.idx, func(a, b int) bool {
			return m.h.deep[m.h.all[m.h.idx[a]].ID] > m.h.deep[m.h.all[m.h.idx[b]].ID]
		})
	} else {
		terms := strings.Fields(fold(m.filter.Value()))
		score := map[int]int{}
		for i := range m.h.all {
			if len(terms) > 0 {
				sc := fuzzyScore(terms, m.h.all[i].fields())
				if sc == 0 {
					continue
				}
				score[i] = sc
			}
			m.h.idx = append(m.h.idx, i)
		}
		// Best match first; the list is already newest first, which breaks ties.
		sort.SliceStable(m.h.idx, func(a, b int) bool { return score[m.h.idx[a]] > score[m.h.idx[b]] })
	}
	if m.h.cursor >= len(m.h.idx) {
		m.h.cursor = len(m.h.idx) - 1
	}
	if m.h.cursor < 0 {
		m.h.cursor = 0
	}
}

func (m *model) curSession() *Session {
	if len(m.h.idx) == 0 {
		return nil
	}
	return &m.h.all[m.h.idx[m.h.cursor]]
}

func (m *model) hMove(d int) {
	m.h.cursor += d
	if m.h.cursor >= len(m.h.idx) {
		m.h.cursor = len(m.h.idx) - 1
	}
	if m.h.cursor < 0 {
		m.h.cursor = 0
	}
}

func (m *model) updateHistory(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		switch {
		case m.h.deep != nil:
			m.h.deep = nil
			m.applyHistory()
		case m.filter.Value() != "":
			m.filter.SetValue("")
			m.applyHistory()
		default:
			return m, m.switchScreen()
		}
	case "ctrl+r":
		return m, m.switchScreen()
	case "up", "ctrl+p", "ctrl+k":
		m.hMove(-1)
	case "down", "ctrl+n", "ctrl+j":
		m.hMove(1)
	case "pgup":
		m.hMove(-m.listHeight())
	case "pgdown":
		m.hMove(m.listHeight())
	case "home":
		m.h.cursor = 0
	case "end":
		m.h.cursor = len(m.h.idx) - 1
	case "enter":
		if s := m.curSession(); s != nil {
			m.chosen = &Pin{Kind: "session", Ref: s.ID, Cwd: s.Cwd} // open without pinning
			return m, tea.Quit
		}
	case "ctrl+f":
		q := strings.TrimSpace(m.filter.Value())
		if q == "" {
			m.setStatus("type what to look for first, then press ^f", true)
		} else if !m.h.loaded {
			m.setStatus("still loading sessions…", true)
		} else {
			m.setStatus("searching conversation contents for “"+q+"”…", false)
			return m, m.deepSearchCmd(q)
		}
	case "ctrl+a":
		s := m.curSession()
		if s == nil {
			break
		}
		if name, ok := m.pinnedBy()[s.ID]; ok {
			m.setStatus("already pinned as “"+name+"” — edit it in the pins view (^r)", true)
			break
		}
		c := *s
		m.editNew = &c
		m.mode, m.editFocus = modeEdit, 0
		for i, v := range []string{slug(s.Title()), clip(s.Title(), 120), ""} {
			m.edit[i].SetValue(v)
			m.edit[i].CursorEnd()
			m.edit[i].Blur()
		}
		m.filter.Blur()
		return m, m.edit[0].Focus()
	case "ctrl+y":
		if s := m.curSession(); s != nil {
			m.copy(launchCommand(Pin{Kind: "session", Ref: s.ID, Cwd: s.Cwd}))
		}
	default:
		before := m.filter.Value()
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(k)
		if m.filter.Value() != before {
			m.h.deep = nil // editing the query leaves content-search results
			m.h.cursor = 0
			m.applyHistory()
		}
		return m, cmd
	}
	return m, nil
}

// savePinFromHistory is the edit form's save action when pinning a session.
func (m *model) savePinFromHistory(name, desc, tags string) error {
	for _, p := range m.all {
		if p.Name == name {
			return fmt.Errorf("the name “%s” is already taken", name)
		}
	}
	s := m.editNew
	if err := upsertPin(m.db, Pin{Name: name, Kind: "session", Ref: s.ID, Cwd: s.Cwd, Desc: desc, Tags: tags}); err != nil {
		return err
	}
	m.editNew = nil
	return m.reload()
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	out := strings.Trim(nonSlug.ReplaceAllString(fold(s), "-"), "-")
	if len(out) > 32 {
		out = strings.TrimRight(out[:32], "-")
	}
	if out == "" {
		out = "session"
	}
	return out
}

// ---------- view ----------

func (m *model) historyView() string {
	var b strings.Builder
	info := fmt.Sprintf("%d/%d sessions", len(m.h.idx), len(m.h.all))
	switch {
	case m.h.loading:
		info = "loading sessions…"
	case m.h.searching:
		info = "searching contents…"
	case m.h.deep != nil:
		info = fmt.Sprintf("%d sessions mention “%s”", len(m.h.idx), m.h.deepQuery)
	}
	right := stDim.Render(info)
	left := stTitle.Render("🕘 history ") + m.filter.View()
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	b.WriteString(left + strings.Repeat(" ", gap) + right + "\n")

	folderW, lastW, sizeW, hitsW := 30, 9, 7, 0
	if m.h.deep != nil {
		hitsW = 5
	}
	if m.width < 110 {
		folderW = 0
	}
	titleW := m.width - 4 - folderW - lastW - sizeW - hitsW - 5
	if titleW < 15 {
		titleW = 15
	}
	hits := ""
	if hitsW > 0 {
		hits = cell("HITS", hitsW)
	}
	b.WriteString(stHeader.Render("    "+joinCells(cell("TITLE", titleW), cell("FOLDER", folderW), cell("LAST", lastW), cell("SIZE", sizeW), hits)) + "\n")

	pinned := m.pinnedBy()
	lh := m.listHeight()
	if m.h.cursor < m.h.offset {
		m.h.offset = m.h.cursor
	}
	if m.h.cursor >= m.h.offset+lh {
		m.h.offset = m.h.cursor - lh + 1
	}
	for i := 0; i < lh; i++ {
		vi := m.h.offset + i
		if vi >= len(m.h.idx) {
			if i == 0 && len(m.h.idx) == 0 && !m.h.loading && !m.h.searching {
				msg := "  no matches — ^f searches inside conversations, esc clears"
				if m.h.deep != nil {
					msg = "  no conversation mentions all of those words — esc to go back"
				}
				b.WriteString(stDim.Render(msg) + "\n")
			} else {
				b.WriteString("\n")
			}
			continue
		}
		s := m.h.all[m.h.idx[vi]]
		star := "  "
		if _, ok := pinned[s.ID]; ok {
			star = "★ "
		}
		h := ""
		if hitsW > 0 {
			h = cell(fmt.Sprint(m.h.deep[s.ID]), hitsW)
		}
		size := cell(humanSize(s.Size), sizeW)
		if vi == m.h.cursor {
			row := "▸ " + star + joinCells(cell(s.Title(), titleW), cell(shortPath(s.Cwd), folderW), cell(ago(s.ModTime), lastW), size, h)
			b.WriteString(stSel.Render(cell(row, m.width)) + "\n")
		} else {
			b.WriteString("  " + stTag.Render(star) + joinCells(cell(s.Title(), titleW), stDim.Render(cell(shortPath(s.Cwd), folderW)),
				stDim.Render(cell(ago(s.ModTime), lastW)), stDim.Render(size), stDim.Render(h)) + "\n")
		}
	}

	b.WriteString(stDim.Render(strings.Repeat("─", m.width)) + "\n")
	if m.mode == modeEdit {
		b.WriteString(m.editPanel("pin this session as…"))
	} else {
		b.WriteString(m.historyDetail(pinned))
	}
	b.WriteString(m.statusLine())
	b.WriteString(m.help())
	return b.String()
}

func (m *model) historyDetail(pinned map[string]string) string {
	lines := make([]string, 4)
	if s := m.curSession(); s != nil {
		lines[0] = stLabel.Render("command") + launchCommand(Pin{Kind: "session", Ref: s.ID, Cwd: s.Cwd})
		titles := s.AITitle
		if s.CustomTitle != "" && s.CustomTitle != s.AITitle {
			titles = s.CustomTitle + stDim.Render("  ·  auto title: "+s.AITitle)
		}
		if name, ok := pinned[s.ID]; ok {
			titles += stTag.Render("  ★ pinned as " + name)
		}
		lines[1] = stLabel.Render("title") + titles
		lines[2] = stLabel.Render("first msg") + stDim.Render(runewidth.Truncate(s.FirstPrompt, m.width-14, "…"))
		lines[3] = stLabel.Render("last msg") + stDim.Render(runewidth.Truncate(s.LastPrompt, m.width-14, "…"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}
