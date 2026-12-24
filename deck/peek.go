package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// A peek: a link to what deck shows (a pull request, a Linear ticket, a
// Sentry issue) clicked in the details, shown over deck as the details
// full screen would show it, the row selected staying so: deck dimmed
// around it, its tabs and scroll its own; to look, not to act (o opens its
// page, esc closes it). A link clicked in a peek: another, over it (esc:
// back to it). Its row: the one listed for it, else its own, headed by a
// fetch of its own (see peekHead)
type peek struct {
	url, kind, id string // kind: pr (id: owner/repo#number), ticket (its ID), issue (Sentry's id)
	own           *board.Row
	tab, scroll   int
	tabRow        string
	head          fetched // its own row's head (a listed one's: none)
	heading       bool    // under way
	search        search  // its own (deck's, while it's drawn or keyed: see inPeek)
}

var (
	linearIssuePath = regexp.MustCompile(`^https://linear\.app/[^/]+/issue/([A-Za-z][A-Za-z0-9]*-[0-9]+)`)
	sentryIssuePath = regexp.MustCompile(`^https://[a-z0-9-]*\.?sentry\.io/(?:organizations/[^/]+/)?issues/([0-9]+)`)
)

// peekOf: the peek a link opens (nil: not one deck shows)
func peekOf(url string) *peek {
	if ref, _ := pullRef(url); ref != "" {
		return &peek{url: url, kind: "pr", id: ref, tab: -1}
	}
	if m := linearIssuePath.FindStringSubmatch(url); m != nil {
		return &peek{url: url, kind: "ticket", id: strings.ToUpper(m[1]), tab: -1}
	}
	if m := sentryIssuePath.FindStringSubmatch(url); m != nil {
		return &peek{url: url, kind: "issue", id: m[1], tab: -1}
	}
	return nil
}

// peekRow: p's row: the one listed for what it shows (its own row's, a
// ticket's: the stages' over the projects'), else its own
func (m *model) peekRow(p *peek) *board.Row {
	var found *board.Row
	for _, r := range m.rows {
		switch {
		case p.kind == "pr" && r.Key == "pr:"+p.id:
			return r
		case p.kind == "ticket" && r.Ticket != nil && r.Ticket.ID == p.id && (found == nil || found.Group == board.Projects):
			found = r
		case p.kind == "issue" && r.Issue != nil && r.Issue.ID == p.id:
			return r
		}
	}
	if found != nil {
		return found
	}
	if p.own == nil {
		p.own = ownPeekRow(p)
	}
	return p.own
}

// ownPeekRow: the row of what p shows, not listed: as a review's, a
// ticket's, an issue's, headed by its id until fetched (see peekHead)
func ownPeekRow(p *peek) *board.Row {
	key := "peek:" + p.kind + ":" + p.id
	switch p.kind {
	case "pr":
		repo, n, _ := strings.Cut(p.id, "#")
		number, _ := strconv.Atoi(n)
		return &board.Row{Key: key, Group: board.Review, Stage: board.StReview, Repo: repo, Number: number, URL: p.url,
			Task: "review", Title: "#" + n}
	case "ticket":
		t := &board.Ticket{ID: p.id, Title: p.id}
		return &board.Row{Key: key, Group: board.Plan, Stage: board.StTicket, Ticket: t, Title: p.id, URL: p.url,
			CI: board.TicketFace(t), Review: board.PriorityFace(0)}
	}
	is := &board.Issue{ID: p.id, Short: p.id}
	return &board.Row{Key: key, Group: board.Errors, Stage: board.StIssue, Issue: is, Title: p.id, URL: p.url}
}

// peekShown: the peek on top (nil: none)
func (m *model) peekShown() *peek {
	if len(m.peeks) == 0 {
		return nil
	}
	return m.peeks[len(m.peeks)-1]
}

// peekBox: where the peek on top sits: its frame's top left, its size
// (a margin all round deck, its bottom line its own)
func (m *model) peekBox() (x, y, width, height int) {
	mx, my := min(4, max(m.width/20, 1)), 2
	return mx, my, max(m.width-2*mx, 10), max(m.height-2*my, 6)
}

// inPeek: fn run as if p's row were the one selected, its details full
// screen in the peek's frame (its tab, its scroll, the frame's size), all
// back as they were after: the selection, the list, the search, untouched
func (m *model) inPeek(p *peek, fn func()) {
	_, _, width, height := m.peekBox()
	tab, tabRow, scroll, full, w, h, chord := m.tab, m.tabRow, m.scroll, m.detailFull, m.width, m.height, m.chord
	m.peekOn = m.peekRow(p)
	m.search, p.search = p.search, m.search
	m.tab, m.tabRow, m.scroll, m.detailFull = p.tab, p.tabRow, p.scroll, true
	m.width, m.height = width-2, height-1 // (inside its border: its details as tall, see listHeight)
	if m.tab < 0 {
		m.tabRow = "" // (where it lands, see shownTab)
	}
	fn()
	p.tab, p.tabRow, p.scroll = m.tab, m.tabRow, m.scroll
	m.peekOn = nil
	m.search, p.search = p.search, m.search
	m.tab, m.tabRow, m.scroll, m.detailFull, m.width, m.height, m.chord = tab, tabRow, scroll, full, w, h, chord
}

// openPeek: the peek of a link clicked (in a peek too: over it); not one
// deck shows: nil
func (m *model) openPeek(url string) tea.Cmd {
	p := peekOf(url)
	if p == nil {
		return nil
	}
	// What's typed under it: kept, as entered; é then enter in it: the last
	// one there again
	p.search = newSearch()
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	if under := m.peekShown(); under != nil {
		if under.search.typing {
			m.inPeek(under, func() { m.searchKey(enter) })
		}
		p.search.last = cmp.Or(under.search.query, under.search.last)
	} else {
		if m.search.typing {
			m.searchKey(enter)
		}
		if m.filtering {
			m.filtering = false
			m.filter.Blur()
		}
		p.search.last = cmp.Or(m.search.query, m.search.last)
	}
	m.peeks = append(m.peeks, p)
	return m.peekFetch()
}

// closePeek: the one under it, else deck
func (m *model) closePeek() tea.Cmd {
	m.peeks = m.peeks[:len(m.peeks)-1]
	m.chord = ""
	return m.peekFetch()
}

// typingSearch: whether a search is typed: the peek's on top, else deck's
func (m *model) typingSearch() bool {
	if p := m.peekShown(); p != nil && m.peekOn == nil {
		return p.search.typing
	}
	return m.search.typing
}

// searchersOf: the searches session's Agent tab is read for: deck's, a
// peek's (see searchesAgent)
func (m *model) searchersOf(session string) []*search {
	var out []*search
	if m.searchesAgent(session) {
		out = append(out, &m.search)
	}
	for _, p := range m.peeks {
		on := false
		m.inPeek(p, func() { on = m.searchesAgent(session) })
		if on {
			out = append(out, &p.search)
		}
	}
	return out
}

// pollShown: the Agent tab shown read again: the peek's on top, else the
// selected row's
func (m *model) pollShown() tea.Cmd {
	if p := m.peekShown(); p != nil {
		var cmd tea.Cmd
		if m.inPeek(p, func() { cmd = m.pollTranscript() }); cmd != nil {
			return cmd
		}
	}
	return m.pollTranscript()
}

// peekFetch: what the peek on top shows, fetched as the details are (see
// fetchDetails), its own row's head too (see peekHead)
func (m *model) peekFetch() tea.Cmd {
	p := m.peekShown()
	if p == nil {
		return nil
	}
	var cmd tea.Cmd
	m.inPeek(p, func() { cmd = tea.Batch(m.fetchDetails(), m.peekHead(p), m.pollTranscript()) })
	return cmd
}

// peekHeadMsg: a peek's own row's head, fetched (see peekHead)
type peekHeadMsg struct {
	p   *peek
	out string
	err string
}

// peekHead: the head of p's own row (not listed: its title, who…),
// fetched once: a pull request's (github_pr_head), a Sentry issue's
// (sentry_issue); a ticket's comes with its details (see linear_issue)
func (m *model) peekHead(p *peek) tea.Cmd {
	if m.peekRow(p) != p.own || p.heading || !p.head.at.IsZero() || p.head.err != "" || p.kind == "ticket" {
		return nil
	}
	p.heading = true
	sh := m.sh
	fn, args := "github_pr_head", []string{}
	if p.kind == "pr" {
		repo, n, _ := strings.Cut(p.id, "#")
		args = []string{repo, n}
	} else {
		fn, args = "sentry_issue", []string{p.id}
	}
	return func() tea.Msg {
		out, err := sh(fn, args...)
		if err != nil {
			return peekHeadMsg{p: p, err: firstLine(cmp.Or(out, err.Error()))}
		}
		return peekHeadMsg{p: p, out: out}
	}
}

// gotPeekHead: its own row headed as fetched (a failure: kept, its id
// heading it still)
func (m *model) gotPeekHead(msg peekHeadMsg) {
	p := msg.p
	p.heading = false
	if msg.err != "" {
		p.head.failed(msg.err, m.now)
		return
	}
	p.head.at = m.now
	r := p.own
	switch p.kind {
	case "pr":
		var pr struct {
			Title     string
			Author    struct{ Login string }
			Additions int
			Deletions int
			IsDraft   bool
			State     string
		}
		if json.Unmarshal([]byte(msg.out), &pr) == nil {
			r.Title, r.Creator, r.Add, r.Del, r.Sized, r.Draft = pr.Title, pr.Author.Login, pr.Additions, pr.Deletions, true, pr.IsDraft
		}
	case "issue":
		var is struct {
			ShortID                         string `json:"shortId"`
			Level, Substatus, Priority      string
			Culprit, Project                string
			Type, Value, Filename, Function string
			Count, UserCount                int
			FirstSeen                       time.Time
			IsUnhandled                     bool
			Assignee                        string
		}
		if json.Unmarshal([]byte(msg.out), &is) == nil {
			*r.Issue = board.Issue{ID: p.id, Short: cmp.Or(is.ShortID, p.id), Level: is.Level, Substatus: is.Substatus,
				Priority: is.Priority, Type: is.Type, Message: is.Value, Culprit: is.Culprit, File: is.Filename,
				Func: is.Function, Assignee: is.Assignee, Project: is.Project, Events: is.Count, Users: is.UserCount,
				First: is.FirstSeen, Unhandled: is.IsUnhandled}
			r.Title, r.CI = board.IssueTitle(r.Issue), is.Level
		}
	}
}

// peekTicket: a peek's own ticket row, as its details tell it (linear_issue:
// the issue in full), once fetched
func (m *model) peekTicket(p *peek) {
	r := p.own
	if p.kind != "ticket" || r == nil || m.peekRow(p) != r {
		return
	}
	d := m.tickets[p.id]
	if d == nil || d.Issue.Title == "" {
		return
	}
	is := d.Issue
	t := r.Ticket
	t.Title, t.State, t.Type, t.Priority = is.Title, is.Status, is.StatusType, is.Priority.Value
	t.Team, t.Project, t.Labels, t.Creator = is.Team, is.Project, is.Labels, is.CreatedBy
	t.Created, t.Started = is.CreatedAt, is.StartedAt
	if due, err := time.Parse(time.DateOnly, is.DueDate); err == nil {
		t.Due = due
	}
	t.Assignee, t.Unassigned = is.Assignee, is.Assignee == ""
	r.Title, r.CI, r.Review, r.Since = is.Title, board.TicketFace(t), board.PriorityFace(t.Priority), is.UpdatedAt
	r.Faded = t.Closed()
}

// unlinked: l, its hyperlinks (OSC 8, see hyperlink) and images (kitty's
// placeholders, see picLines) gone: under a peek, nothing to click there
func unlinked(l string) string {
	l = oscSeq.ReplaceAllString(l, "")
	if !strings.ContainsRune(l, placeholder) {
		return l
	}
	return ansi.Strip(strings.Map(func(r rune) rune {
		switch {
		case r == placeholder:
			return ' '
		case unicode.Is(unicode.Mn, r): // (its row's, its column's: see diacritics.go)
			return -1
		}
		return r
	}, l))
}

// placeholder: the character kitty draws an image's cells over
const placeholder = '\U0010EEEE'

var (
	oscSeq = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	sgrSeq = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)
)

// fadeBy: how much of a color is left under a peek, the rest the
// background's
const fadeBy = 0.4

// fade: l (styled) faded into the background, as deck lies under a peek,
// all its colors alike: each (its true colors, the terminal's as the theme
// has them, the foreground's for text with none) blended into the theme's
// background (see fadeBy); its faint text faint still. No theme: its
// colors dropped, dimmed
func fade(l string) string {
	if fadeBg == "" {
		return dim.Render(ansi.Strip(l))
	}
	faded := func(c string) string { // (an SGR's: r;g;b)
		var r, g, b int
		fmt.Sscanf(blend(c, fadeBg, fadeBy), "#%02x%02x%02x", &r, &g, &b)
		return fmt.Sprintf("%d;%d;%d", r, g, b)
	}
	text := "" // (text with no color of its own: the foreground's, faded)
	if c := fadeTones[-1]; c != "" {
		text = "38;2;" + faded(c)
	}
	tone := func(kind string, i int) (string, bool) {
		if c := fadeTones[i]; c != "" {
			return kind + ";2;" + faded(c), true
		}
		return "", false
	}
	out := sgrSeq.ReplaceAllStringFunc(l, func(seq string) string {
		params := strings.Split(sgrSeq.FindStringSubmatch(seq)[1], ";")
		var next []string
		for i := 0; i < len(params); i++ {
			n, err := strconv.Atoi(cmp.Or(params[i], "0"))
			switch {
			case err != nil:
				next = append(next, params[i])
			case n == 0 || n == 39: // (a reset: the text's color again)
				next = append(next, params[i])
				if text != "" {
					next = append(next, text)
				}
			case n >= 30 && n <= 37 || n >= 90 && n <= 97:
				if t, ok := tone("38", n%10+8*boolInt(n >= 90)); ok {
					next = append(next, t)
				} else {
					next = append(next, params[i])
				}
			case n >= 40 && n <= 47 || n >= 100 && n <= 107:
				if t, ok := tone("48", n%10+8*boolInt(n >= 100)); ok {
					next = append(next, t)
				} else {
					next = append(next, params[i])
				}
			case (n == 38 || n == 48) && i+2 < len(params) && params[i+1] == "5":
				c, _ := strconv.Atoi(params[i+2])
				if t, ok := tone(params[i], c); ok && c < 16 {
					next = append(next, t)
				} else {
					next = append(next, params[i:i+3]...)
				}
				i += 2
			case (n == 38 || n == 48) && i+4 < len(params) && params[i+1] == "2":
				r, _ := strconv.Atoi(params[i+2])
				g, _ := strconv.Atoi(params[i+3])
				b, _ := strconv.Atoi(params[i+4])
				next = append(next, params[i]+";2;"+faded(fmt.Sprintf("#%02x%02x%02x", r, g, b)))
				i += 4
			default:
				next = append(next, params[i])
			}
		}
		return "\x1b[" + strings.Join(next, ";") + "m"
	})
	if text != "" {
		out = "\x1b[" + text + "m" + out
	}
	return out + "\x1b[0m"
}

// peekKey: a key in a peek: esc (q, a right click) closes it, back to the
// one under it, else deck (esc: its search cleared first); o opens its page;
// its tabs, its scroll, its search (é ? n N, its own: see search.go), yy its
// link copied, as in the details full screen; any other: nothing (a peek
// is to look)
func (m *model) peekKey(msg tea.KeyMsg) tea.Cmd {
	p := m.peekShown()
	k := msg.String()
	if p.search.typing {
		if k == "ctrl+c" { // (as esc, see cancelKey)
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		}
		var cmd tea.Cmd
		m.inPeek(p, func() { cmd = m.searchKey(msg) })
		return tea.Batch(cmd, m.peekFetch())
	}
	switch k {
	case "esc", "q", "à":
		if k == "esc" && p.search.query != "" {
			p.search.query, m.chord = "", ""
			return nil
		}
		return m.closePeek()
	case "o":
		return m.browse(p.url, p.url)
	}
	if k == "ctrl+s" { // (its own row's checkout; the peek left as it is)
		var cmd tea.Cmd
		m.inPeek(p, func() { cmd = m.gitKey() })
		return cmd
	}
	chord := m.chord
	if chord != "" && chord+k != "gg" && chord+k != "yy" {
		m.chord = ""
		return nil
	}
	switch k {
	case "j", "down", "k", "up", "G", "ctrl+d", "ctrl+u", "pgdown", "pgup", "home", "end", "ctrl+n", "ctrl+p", "alt+tab", "alt+shift+tab", "g", "y", "é", "?", "n", "N":
	default:
		if tabOfKey(k) < 0 { // (its tabs by their keys too, see tabKeys)
			m.chord = ""
			return nil
		}
	}
	var cmd tea.Cmd
	m.inPeek(p, func() {
		m.chord = chord
		cmd = m.key(msg)
		chord = m.chord
	})
	m.chord = chord
	return tea.Batch(cmd, m.peekFetch())
}

// peekMouse: the mouse in a peek: a link in it clicked (see clickPic), its
// tabs clicked, the wheel scrolling it (shift: its tabs), a right click
// closing it; the rest of deck: nothing, under it
func (m *model) peekMouse(msg tea.MouseMsg) tea.Cmd {
	if open := m.clickPic(msg); open != nil {
		return open
	}
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	if msg.Button == tea.MouseButtonRight {
		return m.closePeek()
	}
	x, y, width, height := m.peekBox()
	if msg.X <= x || msg.X >= x+width-1 || msg.Y <= y || msg.Y >= y+height-1 { // (its frame, deck under it)
		return nil
	}
	p := m.peekShown()
	// As the details full screen take it: their pane's left edge at 0,
	// their tabs' line at 0
	at := msg
	at.X, at.Y = msg.X-x-1, msg.Y-y-1
	var cmd tea.Cmd
	m.inPeek(p, func() {
		if m.wheel(at) || m.click(at) {
			cmd = m.fetchDetails()
		}
	})
	return tea.Batch(cmd, m.peekFetch())
}

// viewPeek: frame (deck's, as drawn), the peek on top over it: deck faded
// and its links gone under it, the peek in a frame, its keys on deck's
// bottom line
func (m *model) viewPeek(frame string) string {
	p := m.peekShown()
	px, py, width, height := m.peekBox()
	var body, found string
	m.inPeek(p, func() {
		m.search.inPane = false
		m.peekTicket(p)
		_, detailW := m.panes()
		body = m.detailPane(detailW)
		if box := m.typedBox(); box != nil { // (over it, as over deck)
			top, _ := m.typedRows()
			body = overlay(body, box, max((m.width-w(box[0]))/2, 0), top)
		} else {
			found = m.searchPill()
		}
	})
	inner := width - 2
	box := []string{cardLine.Render("╭" + strings.Repeat("─", inner) + "╮")}
	for _, l := range strings.Split(body, "\n")[:min(strings.Count(body, "\n")+1, height-2)] {
		box = append(box, cardLine.Render("│")+pad(cut(l, inner), inner)+cardLine.Render("│"))
	}
	for len(box) < height-1 {
		box = append(box, cardLine.Render("│")+strings.Repeat(" ", inner)+cardLine.Render("│"))
	}
	box = append(box, cardLine.Render("╰"+strings.Repeat("─", inner)+"╯"))
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		l = unlinked(l)
		if i < py || i >= py+len(box) {
			lines[i] = fade(l)
			continue
		}
		left := ansi.Truncate(l, px, "")
		left += strings.Repeat(" ", max(px-ansi.StringWidth(left), 0))
		right := ansi.TruncateLeft(l, px+width, "")
		lines[i] = fade(left) + box[i-py] + fade(right)
	}
	esc := " close · "
	if found != "" || p.search.typing {
		esc = " clear the search · "
	}
	hint := " " + dim.Render("esc") + esc + dim.Render("o") + " open in the browser · " + dim.Render("ctrl+(shift+)tab") + " tabs · " +
		dim.Render("j/k") + " scroll · " + dim.Render("é/?") + " search"
	if found != "" {
		hint = found + " " + dim.Render(sepThin) + hint
	}
	if said := m.barTold(m.width / 2); said != "" { // (what a key in it just told, first)
		hint = said + " " + dim.Render(sepThin) + hint
	}
	if len(m.peeks) > 1 {
		hint += dim.Render(" · ") + accent.Render(strconv.Itoa(len(m.peeks))+" peeks deep")
	}
	if len(lines) > 0 {
		lines[len(lines)-1] = cut(hint, m.width)
	}
	return strings.Join(lines, "\n")
}
