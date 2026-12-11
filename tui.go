package main

import (
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

type mode int

const (
	modeBrowse mode = iota
	modeConfirmDelete
	modeEdit
)

var (
	kindNames = []string{"all", "session", "agent"}
	sortNames = []string{"recent", "most used", "name"}

	// Every color adapts to the terminal background (Light: …, Dark: …).
	ac = func(light, dark string) lipgloss.AdaptiveColor {
		return lipgloss.AdaptiveColor{Light: light, Dark: dark}
	}

	stTitle   = lipgloss.NewStyle().Bold(true).Foreground(ac("#C2185B", "#FF79C6"))
	stHeader  = lipgloss.NewStyle().Bold(true).Foreground(ac("#4B5563", "#9CA3AF"))
	stSel     = lipgloss.NewStyle().Bold(true).Foreground(ac("#0B1F44", "#FFFFFF")).Background(ac("#C9DCFF", "#3B4A7A"))
	stDim     = lipgloss.NewStyle().Foreground(ac("#6B7280", "#8B8B8B"))
	stSession = lipgloss.NewStyle().Foreground(ac("#1565C0", "#4FC3F7"))
	stAgent   = lipgloss.NewStyle().Foreground(ac("#8E24AA", "#CE93D8"))
	stTag     = lipgloss.NewStyle().Foreground(ac("#2E7D32", "#8BC48A"))
	stWarn    = lipgloss.NewStyle().Bold(true).Foreground(ac("#C62828", "#FF6B6B"))
	stOK      = lipgloss.NewStyle().Foreground(ac("#2E7D32", "#8BE28B"))
	stKey     = lipgloss.NewStyle().Bold(true).Foreground(ac("#111827", "#F3F4F6"))
	stLabel   = lipgloss.NewStyle().Foreground(ac("#6B7280", "#9CA3AF")).Width(13)
)

type model struct {
	db         *sql.DB
	all        []Pin
	view       []int
	cursor     int
	offset     int
	filter     textinput.Model
	kindFilter int
	sortBy     int
	mode       mode
	edit       [3]textinput.Model
	editFocus  int
	editTarget string
	status     string
	statusErr  bool
	width      int
	height     int
	chosen     *Pin
	info       map[string]sessInfo

	screen    int
	pinsQuery string
	h         histState
	editNew   *Session // set while pinning a session from history
	startCmd  tea.Cmd
	sessByID  map[string]*Session
}

func newModel(db *sql.DB, initial string) (*model, error) {
	ti := textinput.New()
	ti.Prompt = "🔎 "
	ti.Placeholder = "type to search…"
	ti.SetValue(initial)
	ti.Focus()
	m := &model{db: db, filter: ti, info: map[string]sessInfo{}, width: 120, height: 30}
	labels := []string{"name", "description", "tags"}
	for i := range m.edit {
		e := textinput.New()
		e.Prompt = ""
		e.Placeholder = labels[i]
		e.CharLimit = 300
		m.edit[i] = e
	}
	return m, m.reload()
}

func (m *model) reload() error {
	ps, err := loadPins(m.db)
	if err != nil {
		return err
	}
	m.all = ps
	m.apply()
	return nil
}

// fold makes search case- and accent-insensitive in any language: "ubersicht"
// finds "Übersicht", "istanbul" finds "İstanbul", "cafe" finds "Café".
var dotless = strings.NewReplacer("ı", "i", "İ", "i", "ß", "ss", "ø", "o", "Ø", "o", "ł", "l", "Ł", "l")

var stripMarks = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

func fold(s string) string {
	out, _, err := transform.String(stripMarks, dotless.Replace(s))
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

func recency(p Pin) time.Time {
	if !p.LastUsed.IsZero() {
		return p.LastUsed
	}
	return p.Created
}

func (m *model) apply() {
	terms := strings.Fields(fold(m.filter.Value()))
	m.view = m.view[:0]
	score := map[int]int{}
	for i, p := range m.all {
		if m.kindFilter == 1 && p.Kind != "session" || m.kindFilter == 2 && p.Kind != "agent" {
			continue
		}
		if len(terms) > 0 {
			s := fuzzyScore(terms, m.pinFields(p))
			if s == 0 {
				continue
			}
			score[i] = s
		}
		m.view = append(m.view, i)
	}
	sort.SliceStable(m.view, func(a, b int) bool {
		if sa, sb := score[m.view[a]], score[m.view[b]]; sa != sb {
			return sa > sb // best match first while searching
		}
		pa, pb := m.all[m.view[a]], m.all[m.view[b]]
		switch m.sortBy {
		case 1:
			if pa.Uses != pb.Uses {
				return pa.Uses > pb.Uses
			}
		case 2:
			return fold(pa.Name) < fold(pb.Name)
		}
		return recency(pa).After(recency(pb))
	})
	if m.cursor >= len(m.view) {
		m.cursor = len(m.view) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// pinFields are what the pin search looks at. For a pinned session it includes
// the conversation's titles and first and last messages from the history cache.
func (m *model) pinFields(p Pin) []field {
	f := []field{{fold(p.Name), 3}, {fold(p.Desc), 2}, {fold(p.Tags), 2}, {fold(p.Cwd), 1}, {p.Kind, 1}}
	if s, ok := m.sessByID[p.Ref]; ok && p.Kind == "session" {
		f = append(f, s.fields()[:4]...)
	}
	return f
}

func (m *model) current() *Pin {
	if len(m.view) == 0 {
		return nil
	}
	return &m.all[m.view[m.cursor]]
}

func (m *model) setStatus(s string, isErr bool) { m.status, m.statusErr = s, isErr }

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, m.startCmd}
	if !m.h.loaded && !m.h.loading {
		cmds = append(cmds, m.loadSessionsCmd()) // titles and messages for the pin search
	}
	return tea.Batch(cmds...)
}

func (m *model) listHeight() int {
	h := m.height - 9 // title, header, separator, 4 detail lines, status, help
	if h < 3 {
		h = 3
	}
	return h
}

func (m *model) move(d int) {
	m.cursor += d
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.view) {
		m.cursor = len(m.view) - 1
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case sessionsLoadedMsg:
		m.h.loading, m.h.loaded = false, msg.err == nil
		if msg.err != nil {
			m.setStatus("cannot read sessions: "+msg.err.Error(), true)
		}
		m.h.all = msg.list
		m.sessByID = make(map[string]*Session, len(msg.list))
		for i := range m.h.all {
			m.sessByID[m.h.all[i].ID] = &m.h.all[i]
		}
		m.applyHistory()
		m.apply()
		return m, nil
	case deepDoneMsg:
		m.h.searching = false
		if msg.query != strings.TrimSpace(m.filter.Value()) || m.screen != screenHistory {
			return m, nil // the query changed meanwhile
		}
		m.h.deep, m.h.deepQuery, m.h.cursor = msg.hits, msg.query, 0
		m.applyHistory()
		m.setStatus(fmt.Sprintf("content search: %d sessions mention “%s” — esc returns to the full list", len(m.h.idx), msg.query), false)
		return m, nil
	case tea.KeyMsg:
		switch m.mode {
		case modeConfirmDelete:
			return m.updateConfirm(msg)
		case modeEdit:
			return m.updateEdit(msg)
		}
		if m.screen == screenHistory {
			return m.updateHistory(msg)
		}
		return m.updateBrowse(msg)
	}
	return m, nil
}

func (m *model) updateBrowse(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.apply()
			return m, nil
		}
		return m, tea.Quit
	case "up", "ctrl+p", "ctrl+k":
		m.move(-1)
	case "down", "ctrl+n", "ctrl+j":
		m.move(1)
	case "pgup":
		m.move(-m.listHeight())
	case "pgdown":
		m.move(m.listHeight())
	case "home":
		m.cursor = 0
	case "end":
		m.cursor = len(m.view) - 1
	case "enter":
		if p := m.current(); p != nil {
			c := *p
			m.chosen = &c
			return m, tea.Quit
		}
	case "ctrl+r":
		return m, m.switchScreen()
	case "tab":
		m.kindFilter = (m.kindFilter + 1) % 3
		m.apply()
	case "ctrl+s":
		m.sortBy = (m.sortBy + 1) % 3
		m.apply()
	case "ctrl+d":
		if p := m.current(); p != nil {
			m.mode = modeConfirmDelete
		}
	case "ctrl+e":
		if p := m.current(); p != nil {
			m.mode, m.editTarget, m.editFocus = modeEdit, p.Name, 0
			for i, v := range []string{p.Name, p.Desc, p.Tags} {
				m.edit[i].SetValue(v)
				m.edit[i].CursorEnd()
				m.edit[i].Blur()
			}
			m.filter.Blur()
			return m, m.edit[0].Focus()
		}
	case "ctrl+y":
		if p := m.current(); p != nil {
			m.copy(launchCommand(*p))
		}
	default:
		before := m.filter.Value()
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(k)
		if m.filter.Value() != before {
			m.cursor = 0
			m.apply()
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) updateConfirm(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "y", "Y", "enter":
		if p := m.current(); p != nil {
			name := p.Name
			if err := deletePin(m.db, name); err != nil {
				m.setStatus("unpin failed: "+err.Error(), true)
			} else {
				m.setStatus("unpinned: "+name+" (session kept — find it again in history, ^r)", false)
			}
			_ = m.reload()
		}
	case "ctrl+c":
		return m, tea.Quit
	}
	m.mode = modeBrowse
	return m, nil
}

func (m *model) updateEdit(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.mode, m.editNew = modeBrowse, nil
		m.setStatus("cancelled", false)
		return m, m.filter.Focus()
	case "tab", "down", "shift+tab", "up":
		m.edit[m.editFocus].Blur()
		if s := k.String(); s == "shift+tab" || s == "up" {
			m.editFocus = (m.editFocus + 2) % 3
		} else {
			m.editFocus = (m.editFocus + 1) % 3
		}
		return m, m.edit[m.editFocus].Focus()
	case "enter":
		name := strings.TrimSpace(m.edit[0].Value())
		if name == "" {
			m.setStatus("name cannot be empty", true)
			return m, nil
		}
		if m.editNew != nil {
			if err := m.savePinFromHistory(name, strings.TrimSpace(m.edit[1].Value()), strings.TrimSpace(m.edit[2].Value())); err != nil {
				m.setStatus("cannot pin: "+err.Error(), true)
				return m, nil
			}
			m.mode = modeBrowse
			m.setStatus("★ pinned as “"+name+"” — it is now in your pins (^r)", false)
			return m, m.filter.Focus()
		}
		err := updatePin(m.db, m.editTarget, name, strings.TrimSpace(m.edit[1].Value()), strings.TrimSpace(m.edit[2].Value()))
		if err != nil {
			m.setStatus("save failed: "+err.Error(), true)
			return m, nil
		}
		m.setStatus("saved: "+name, false)
		m.mode = modeBrowse
		_ = m.reload()
		for i, idx := range m.view {
			if m.all[idx].Name == name {
				m.cursor = i
			}
		}
		return m, m.filter.Focus()
	}
	var cmd tea.Cmd
	m.edit[m.editFocus], cmd = m.edit[m.editFocus].Update(k)
	return m, cmd
}

// ---------- view ----------

func cell(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return runewidth.FillRight(runewidth.Truncate(s, w, "…"), w)
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 120*24*time.Hour:
		return fmt.Sprintf("%dw ago", int(d.Hours()/24/7))
	}
	return t.Format("2006-01-02")
}

func shortPath(p string) string {
	if h, _ := os.UserHomeDir(); h != "" && strings.HasPrefix(p, h) {
		return "~" + p[len(h):]
	}
	return p
}

type cols struct{ name, kind, desc, tags, cwd, last, uses int }

func (m *model) columns() cols {
	c := cols{name: 22, kind: 7, tags: 16, cwd: 22, last: 8, uses: 3}
	if m.width < 110 {
		c.cwd = 0
	}
	if m.width < 85 {
		c.tags, c.uses = 0, 0
	}
	used := 2 + c.name + c.kind + c.tags + c.cwd + c.last + c.uses
	n := 0
	for _, w := range []int{c.name, c.kind, c.tags, c.cwd, c.last, c.uses} {
		if w > 0 {
			n++
		}
	}
	c.desc = m.width - used - n - 1
	if c.desc < 10 {
		c.desc = 10
	}
	return c
}

func joinCells(parts ...string) string {
	var b []string
	for _, p := range parts {
		if p != "" {
			b = append(b, p)
		}
	}
	return strings.Join(b, " ")
}

func (m *model) View() string {
	if m.screen == screenHistory {
		return m.historyView()
	}
	var b strings.Builder
	c := m.columns()

	right := stDim.Render(fmt.Sprintf("%d/%d · type: %s · sort: %s", len(m.view), len(m.all), kindNames[m.kindFilter], sortNames[m.sortBy]))
	left := stTitle.Render("📌 cpin ") + m.filter.View()
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	b.WriteString(left + strings.Repeat(" ", gap) + right + "\n")

	b.WriteString(stHeader.Render("  "+joinCells(cell("NAME", c.name), cell("TYPE", c.kind), cell("DESCRIPTION", c.desc),
		cell("TAGS", c.tags), cell("FOLDER", c.cwd), cell("LAST", c.last), cell("#", c.uses))) + "\n")

	lh := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+lh {
		m.offset = m.cursor - lh + 1
	}
	for i := 0; i < lh; i++ {
		vi := m.offset + i
		if vi >= len(m.view) {
			if len(m.view) == 0 && i == 0 {
				b.WriteString(stDim.Render("  no matches — press esc to clear the search") + "\n")
			} else {
				b.WriteString("\n")
			}
			continue
		}
		p := m.all[m.view[vi]]
		kindSt := stSession
		if p.Kind == "agent" {
			kindSt = stAgent
		}
		uses := ""
		if c.uses > 0 {
			uses = cell(fmt.Sprint(p.Uses), c.uses)
		}
		if vi == m.cursor {
			row := "▸ " + joinCells(cell(p.Name, c.name), cell(p.Kind, c.kind), cell(p.Desc, c.desc),
				cell(p.Tags, c.tags), cell(shortPath(p.Cwd), c.cwd), cell(ago(recency(p)), c.last), uses)
			b.WriteString(stSel.Render(cell(row, m.width)) + "\n")
		} else {
			b.WriteString("  " + joinCells(cell(p.Name, c.name), kindSt.Render(cell(p.Kind, c.kind)), cell(p.Desc, c.desc),
				stTag.Render(cell(p.Tags, c.tags)), stDim.Render(cell(shortPath(p.Cwd), c.cwd)),
				stDim.Render(cell(ago(recency(p)), c.last)), stDim.Render(uses)) + "\n")
		}
	}

	b.WriteString(stDim.Render(strings.Repeat("─", m.width)) + "\n")
	b.WriteString(m.detail())

	b.WriteString(m.statusLine())
	b.WriteString(m.help())
	return b.String()
}

func (m *model) statusLine() string {
	switch {
	case m.mode == modeConfirmDelete && m.current() != nil:
		return stWarn.Render(fmt.Sprintf("Unpin “%s”? The session itself is kept. (y/n)", m.current().Name)) + "\n"
	case m.status != "":
		st := stOK
		if m.statusErr {
			st = stWarn
		}
		return st.Render(runewidth.Truncate(m.status, m.width, "…")) + "\n"
	}
	return "\n"
}

func (m *model) copy(cmd string) {
	if err := copyToClipboard(cmd); err != nil {
		m.setStatus("copy failed: "+err.Error(), true)
	} else {
		m.setStatus("copied: "+cmd, false)
	}
}

func (m *model) editPanel(hint string) string {
	labels := []string{"name", "description", "tags"}
	lines := make([]string, 4)
	for i := range m.edit {
		m.edit[i].Width = m.width - 16
		mark := "  "
		if i == m.editFocus {
			mark = stKey.Render("▸ ")
		}
		lines[i] = mark + stLabel.Render(labels[i]) + m.edit[i].View()
	}
	lines[3] = stDim.Render("  " + hint + " tab: next field · enter: save · esc: cancel")
	return strings.Join(lines, "\n") + "\n"
}

func (m *model) detail() string {
	if m.mode == modeEdit {
		return m.editPanel("")
	}
	lines := make([]string, 4)
	if p := m.current(); p != nil {
		lines[0] = stLabel.Render("command") + launchCommand(*p)
		times := "times"
		if p.Uses == 1 {
			times = "time"
		}
		lines[1] = stLabel.Render("added") + fmt.Sprintf("%s · last opened %s · opened %d %s",
			p.Created.Format("2006-01-02 15:04"), ago(p.LastUsed), p.Uses, times)
		if p.Kind == "session" {
			si, ok := m.info[p.Ref]
			if !ok {
				si = readSessInfo(p.Ref)
				m.info[p.Ref] = si
			}
			if !si.Exists {
				lines[2] = stLabel.Render("transcript") + stWarn.Render("not found — the session may have been deleted")
			} else {
				lines[2] = stLabel.Render("transcript") + fmt.Sprintf("last written %s · %.1f MB",
					ago(si.ModTime), float64(si.Size)/1e6)
				if si.FirstPrompt != "" {
					lines[3] = stLabel.Render("first msg") + stDim.Render(runewidth.Truncate(si.FirstPrompt, m.width-14, "…"))
				}
			}
		} else {
			lines[2] = stLabel.Render("agent") + p.Ref + stDim.Render("  (starts a fresh conversation, no memory)")
		}
	}
	for i := range lines {
		lines[i] = runewidth.Truncate(lines[i], m.width+200, "") // leave room for ANSI codes
	}
	return strings.Join(lines, "\n") + "\n"
}

func (m *model) help() string {
	keys := [][2]string{{"↑↓", "move"}, {"enter", "open"}, {"type", "search"}, {"tab", "filter type"}, {"^s", "sort"},
		{"^e", "edit"}, {"^d", "unpin"}, {"^r", "history"}, {"^y", "copy cmd"}, {"esc", "clear/quit"}}
	if m.screen == screenHistory {
		keys = [][2]string{{"↑↓", "move"}, {"enter", "open"}, {"^a", "pin"}, {"type", "filter titles"}, {"^f", "search contents"},
			{"^r", "pins"}, {"^y", "copy cmd"}, {"esc", "clear/back"}}
	}
	out, w := "", 0
	for i, k := range keys {
		seg := stKey.Render(k[0]) + " " + stDim.Render(k[1])
		sw := runewidth.StringWidth(k[0] + " " + k[1])
		if i > 0 {
			seg, sw = stDim.Render(" · ")+seg, sw+3
		}
		if w+sw > m.width {
			break // drop what does not fit
		}
		out, w = out+seg, w+sw
	}
	return out
}

func launchCommand(p Pin) string {
	if p.Kind == "agent" {
		return fmt.Sprintf("cd %q && claude --agent %s", p.Cwd, p.Ref)
	}
	return fmt.Sprintf("cd %q && claude -r %s", p.Cwd, p.Ref)
}
