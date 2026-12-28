package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// A peek: a link to what deck shows (a pull request, a Linear ticket, a
// Sentry issue) clicked in the details, shown over deck, the row selected
// staying so: deck dimmed around it. To look, not to act (o opens its page,
// esc closes it). A link clicked in a peek: another, over it (esc: back to
// it). Its row: the one listed for it, else its own. A link to a comment:
// on the Discussion tab, at it
type peek struct {
	url, kind, id string // kind: pr (id: owner/repo#number), ticket (its ID), issue (Sentry's id)
	own           *board.Row
	tab, scroll   int
	tabRow        string
	head          fetched // its own row's head (a listed one's: none)
	heading       bool    // under way
	search        search  // its own (deck's, while it's drawn or keyed)
	comment       string  // the one linked, as commentAnchor tells it; "": none
	found         bool    // it, drawn
	moved         bool    // a key or a click since: no longer scrolled to it
}

var (
	linearIssuePath = regexp.MustCompile(`^https://linear\.app/[^/]+/issue/([A-Za-z][A-Za-z0-9]*-[0-9]+)`)
	sentryIssuePath = regexp.MustCompile(`^https://[a-z0-9-]*\.?sentry\.io/(?:organizations/[^/]+/)?issues/([0-9]+)`)
	// #r123: a review comment's too, on a pull request's files page
	commentFragment = regexp.MustCompile(`#(discussion_r|r|issuecomment-|pullrequestreview-|comment-)([0-9a-f]+)`)
)

// commentAnchor: the comment url links, the same for all its links; "": none
func commentAnchor(url string) string {
	m := commentFragment.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	if m[1] == "r" {
		m[1] = "discussion_r"
	}
	return m[1] + m[2]
}

// peekOf: nil: not one deck shows
func peekOf(url string) *peek {
	if ref, _ := pullRef(url); ref != "" {
		return &peek{url: url, kind: "pr", id: ref, tab: -1, comment: commentAnchor(url)}
	}
	if m := linearIssuePath.FindStringSubmatch(url); m != nil {
		return &peek{url: url, kind: "ticket", id: strings.ToUpper(m[1]), tab: -1, comment: commentAnchor(url)}
	}
	if m := sentryIssuePath.FindStringSubmatch(url); m != nil {
		return &peek{url: url, kind: "issue", id: m[1], tab: -1}
	}
	return nil
}

// peekRow: p's row: the one listed for what it shows (the stages' over the
// projects'), else its own
func (m *model) peekRow(p *peek) *board.Row {
	var found *board.Row
	for _, r := range m.rows {
		switch {
		case p.kind == "pr" && r.Key == "pr:"+p.id:
			return r
		case p.kind == "ticket" && r.Ticket != nil && r.Twin == nil && r.Ticket.ID == p.id && (found == nil || found.Group == board.Projects):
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

// ownPeekRow: the row of what p shows, not listed: headed by its id until
// fetched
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

func (m *model) peekShown() *peek {
	if len(m.peeks) == 0 {
		return nil
	}
	return m.peeks[len(m.peeks)-1]
}

func (m *model) peekBox() (x, y, width, height int) {
	mx, my := min(4, max(m.width/20, 1)), 2
	return mx, my, max(m.width-2*mx, 10), max(m.height-2*my, 6)
}

// inPeek: fn run as if p's row were selected, in the peek's frame; the
// selection, the list and the search are as they were after
func (m *model) inPeek(p *peek, fn func()) {
	_, _, width, height := m.peekBox()
	tab, tabRow, scroll, full, w, h, chord := m.tab, m.tabRow, m.scroll, m.detailFull, m.width, m.height, m.chord
	m.peekOn = m.peekRow(p)
	m.search, p.search = p.search, m.search
	m.tab, m.tabRow, m.scroll, m.detailFull = p.tab, p.tabRow, p.scroll, true
	m.width, m.height = width-2, height-1 // inside its border: its details as tall
	if m.tab < 0 {
		m.tabRow = ""
	}
	fn()
	p.tab, p.tabRow, p.scroll = m.tab, m.tabRow, m.scroll
	m.peekOn = nil
	m.search, p.search = p.search, m.search
	m.tab, m.tabRow, m.scroll, m.detailFull, m.width, m.height, m.chord = tab, tabRow, scroll, full, w, h, chord
}

// openPeek: the peek of a link clicked; nil: not one deck shows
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
	if p.comment != "" {
		m.inPeek(p, func() {
			m.setTab(tabDiscussion)
			if key, _ := m.peekComment(); key == "" { // said since they were fetched, maybe
				if f, _ := m.talkFetched(m.peekOn); f != nil {
					f.stale()
				}
			}
		})
	}
	return m.peekFetch()
}

// peekComment: the comment the peek drawn links: its stop's key, and what
// unfolds it (a stop's fold); "": none, or not there
func (m *model) peekComment() (key, fold string) {
	p, r := m.peekShown(), m.peekOn
	if p == nil || r == nil || p.comment == "" || m.shownTab() != tabDiscussion {
		return "", ""
	}
	if r.Ticket != nil {
		if d := m.tickets[r.Ticket.ID]; d != nil {
			for _, c := range d.Comments {
				if short, _, _ := strings.Cut(c.ID, "-"); "comment-"+short == p.comment {
					return c.ID, ""
				}
			}
		}
		return "", ""
	}
	d := m.details[detailKey(r)]
	if d == nil {
		return "", ""
	}
	is := func(url string) bool { return commentAnchor(url) == p.comment }
	for _, t := range d.Threads {
		if t.Resolved {
			fold = t.ID
		} else {
			fold = ""
		}
		if is(t.URL) {
			return cmp.Or(t.Comment, t.ID), fold
		}
		for _, c := range t.Comments {
			if is(c.URL) {
				return cmp.Or(c.ID, t.ID), fold
			}
		}
	}
	for _, c := range d.Comments {
		if is(c.URL) {
			return c.ID, ""
		}
	}
	for _, r := range d.Reviews {
		if is(r.URL) {
			return r.ID, ""
		}
	}
	for _, h := range d.Hidden {
		if is(h.URL) {
			return h.ID, h.ID
		}
	}
	return "", ""
}

// talkFetched: how r's comments were fetched, and whether they're up to
// date; nil: not yet
func (m *model) talkFetched(r *board.Row) (f *fetched, fresh bool) {
	key, lasts := detailKey(r), detailsFresh
	if r.Ticket != nil {
		key, lasts = board.TicketKey(r.Ticket.ID), ticketFresh
		if d := m.tickets[r.Ticket.ID]; d != nil {
			f = &d.fetched
		}
	} else if d := m.details[key]; d != nil {
		f = &d.fetched
	}
	return f, f != nil && f.has() && f.err == "" && !m.fetching[key] && !m.stale(f, lasts)
}

// peekFrame: the comment linked framed; scrolled to (follow) until a key or
// a click once there: details fetched meanwhile may move it
func (m *model) peekFrame(content []string) (out []string, follow *stop) {
	p := m.peekShown()
	if p == nil || p.comment == "" || m.shownTab() != tabDiscussion {
		return content, nil
	}
	key, _ := m.peekComment()
	i := slices.IndexFunc(m.paneStops, func(s stop) bool { return key != "" && s.key == key })
	if i < 0 {
		if _, fresh := m.talkFetched(m.peekOn); fresh && !p.found {
			p.comment = ""
			m.say("The comment linked isn't there: deleted, or not fetched")
		}
		return content, nil
	}
	p.found = true
	s := m.paneStops[i]
	out = slices.Clone(content)
	framed(out, s)
	if p.moved {
		return out, nil
	}
	return out, &s
}

func (m *model) closePeek() tea.Cmd {
	m.peeks = m.peeks[:len(m.peeks)-1]
	m.chord = ""
	return m.peekFetch()
}

func (m *model) typingSearch() bool {
	if p := m.peekShown(); p != nil && m.peekOn == nil {
		return p.search.typing
	}
	return m.search.typing
}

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

// peekFetch: what the peek on top shows, fetched as the details are; its own
// row's head too
func (m *model) peekFetch() tea.Cmd {
	p := m.peekShown()
	if p == nil {
		return nil
	}
	var cmd tea.Cmd
	m.inPeek(p, func() { cmd = tea.Batch(m.fetchDetails(), m.peekHead(p), m.pollTranscript()) })
	return cmd
}

type peekHeadMsg struct {
	p   *peek
	out string
	err string
}

// peekHead: p's own row's head, fetched once: a pull request's
// (github_pr_head), a Sentry issue's (sentry_issue); a ticket's comes with
// its details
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
			return peekHeadMsg{p: p, err: whyOf(out, err)}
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

// unlinked: l with its hyperlinks (OSC 8) and images (kitty's placeholders)
// gone: under a peek, nothing to click there
func unlinked(l string) string {
	l = oscSeq.ReplaceAllString(l, "")
	if !strings.ContainsRune(l, placeholder) {
		return l
	}
	return ansi.Strip(strings.Map(func(r rune) rune {
		switch {
		case r == placeholder:
			return ' '
		case unicode.Is(unicode.Mn, r):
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

// fadeBy: how much of a color is left under a peek
const fadeBy = 0.4

// fade: l (styled) faded into the background, all colors alike; no theme:
// its colors dropped, dimmed
func fade(l string) string {
	if fadeBg == "" {
		return dim.Render(ansi.Strip(l))
	}
	faded := func(c string) string {
		var r, g, b int
		fmt.Sscanf(blend(c, fadeBg, fadeBy), "#%02x%02x%02x", &r, &g, &b)
		return fmt.Sprintf("%d;%d;%d", r, g, b)
	}
	text := "" // text with no color of its own: the foreground's, faded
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
		take := func(layer string, c int, was ...string) {
			if t, ok := tone(layer, c); ok && c < 16 {
				was = []string{t}
			}
			next = append(next, was...)
		}
		for i := 0; i < len(params); i++ {
			n, err := strconv.Atoi(cmp.Or(params[i], "0"))
			switch {
			case err != nil:
				next = append(next, params[i])
			case n == 0 || n == 39:
				next = append(next, params[i])
				if text != "" {
					next = append(next, text)
				}
			case n >= 30 && n <= 37 || n >= 90 && n <= 97:
				take("38", n%10+8*b2i(n >= 90), params[i])
			case n >= 40 && n <= 47 || n >= 100 && n <= 107:
				take("48", n%10+8*b2i(n >= 100), params[i])
			case (n == 38 || n == 48) && i+2 < len(params) && params[i+1] == "5":
				c, _ := strconv.Atoi(params[i+2])
				take(params[i], c, params[i:i+3]...)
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

// peekKey: what only looks works as in deck; what'd act on the row does
// nothing.
func (m *model) peekKey(msg tea.KeyMsg) tea.Cmd {
	p := m.peekShown()
	p.moved = p.found
	k := msg.String()
	if p.search.typing {
		if k == "ctrl+c" { // as esc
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
	if k == "ctrl+s" { // its own row's checkout; the peek left as it is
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
		if tabOfKey(k) < 0 { // its tabs by their keys too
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

// peekMouse: in a peek, its links, tabs and wheel; a right click closes it.
// The rest of deck: nothing, under it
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
	if msg.X <= x || msg.X >= x+width-1 || msg.Y <= y || msg.Y >= y+height-1 { // its frame, deck under it
		return nil
	}
	p := m.peekShown()
	p.moved = p.found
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

// viewPeek: the peek on top over deck's frame: deck faded and its links gone
// under it; its keys on deck's bottom line
func (m *model) viewPeek(frame string) string {
	p := m.peekShown()
	px, py, width, height := m.peekBox()
	var body, found string
	m.inPeek(p, func() {
		m.search.inPane = false
		m.peekTicket(p)
		_, detailW := m.panes()
		body = m.detailPane(detailW)
		var typing bool
		if body, typing = m.overTyped(body); !typing {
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
	if said := m.barTold(m.width / 2); said != "" { // what a key in it just told, first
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
