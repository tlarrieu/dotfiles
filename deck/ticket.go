package main

import (
	"cmp"
	"deck/board"
	"deck/clean"
	"deck/files"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type ticketDetail struct {
	Issue struct {
		Description string
		Attachments []struct{ Title, URL string }
		// Its head, as a row's; the peek's own is not listed
		Title, Status, Team, Project, Assignee string
		StatusType                             string `json:"statusType"`
		CreatedBy                              string `json:"createdBy"`
		Priority                               struct{ Value int }
		Labels                                 []string
		CreatedAt                              time.Time `json:"createdAt"`
		StartedAt                              time.Time `json:"startedAt"`
		UpdatedAt                              time.Time `json:"updatedAt"`
		DueDate                                string    `json:"dueDate"`
		Relations                              struct {
			Blocks    []relation
			BlockedBy []relation `json:"blockedBy"`
			Related   []relation // and the other kinds
		}
	}
	Comments []ticketComment
	History  []ticketEvent
	States   map[string]string // its team's: their types, by name

	fetched
}

// relation: Type: Linear's (related, duplicateOf…); a detail kept from before:
// its id alone
type relation struct{ ID, Type, Title, Status, StatusType string }

// ticketComment: a comment on a ticket; a reply: its thread's first
// comment's id (Linear's threads, a level deep), its parent
type ticketComment struct {
	ID       string
	ParentID string `json:"parentId"`
	Author   struct {
		Name     string
		Username string `json:"displayName"` // to mention them
	}
	Body       string
	URL        string     // "": the ticket's page, its anchor
	Update     bool       // a project's status update
	Health     string     // as of it
	CreatedAt  time.Time  `json:"createdAt"`
	ResolvedAt *time.Time `json:"resolvedAt"` // its thread's first comment's
	Mine       bool
	Acked      bool // or one after it: space
	Sending    bool // not yet taken by Linear
}

// ticketEvent: a change made to a ticket. Said: words and values in turn
// ("Moved from ", "Todo", " to ", "Done"). By: "", it happened by
// itself.
type ticketEvent struct {
	Kind, By string
	At       time.Time
	Said     []string
	Mine     bool
}

const ticketFresh = 2 * time.Minute

type ticketMsg struct {
	id  string
	d   *ticketDetail
	err string
}

func (m *model) fetchTicket(r *board.Row) tea.Cmd {
	id := r.Ticket.ID
	key := board.TicketKey(id)
	var f *fetched
	if d := m.tickets[id]; d != nil {
		f = &d.fetched
	}
	if !m.toFetch(key, f, ticketFresh) {
		return nil
	}
	return m.fetchTicketNow(id)
}

func (m *model) fetchTicketNow(id string) tea.Cmd {
	m.fetching[board.TicketKey(id)] = true
	sh, kept := m.sh, m.keptDir
	return func() tea.Msg {
		out, err := sh("linear_issue", id)
		if err != nil {
			return ticketMsg{id: id, err: "Could not fetch it from Linear: " + whyOf(out, err)}
		}
		var d ticketDetail
		if err := clean.Unmarshal([]byte(out), &d); err != nil {
			return ticketMsg{id: id, err: "Linear's answer made no sense: " + err.Error()}
		}
		keep(kept, board.TicketKey(id), out)
		return ticketMsg{id: id, d: &d}
	}
}

func (m *model) gotTicket(msg ticketMsg) {
	delete(m.fetching, board.TicketKey(msg.id))
	m.prefetched(board.TicketKey(msg.id))
	if d := m.tickets[msg.id]; d != nil && m.outrun(board.TicketKey(msg.id), &d.fetched) {
		return
	}
	landed(m.tickets, msg.id, msg.d, msg.err, m.now)
}

// ticketPane: its Activity tab counted once fetched
func (m *model) ticketPane(r *board.Row, width, height int) string {
	d := m.tickets[r.Ticket.ID]
	fetching := d == nil || d.at.IsZero() && !d.static
	lines := func(tab int, build func() []string) func() []string {
		return func() []string {
			if fetching {
				return build()
			}
			return m.tabLines(r.Key, tab, width, build)
		}
	}
	talk := "Activity" + m.talkCount(r)
	return m.pane(r, []paneTab{
		{tabMain, "Ticket", lines(tabMain, func() []string { return ticketTab(r, d, width, m.now, m.spin.View()) }), true},
		{tabActivity, talk, func() []string {
			if fetching {
				return ticketTalk(d, width, m.now, m.spin.View(), m.lookSince)
			}
			return m.tabStops(r.Key, tabActivity, width, func() ([]string, []stop) {
				return ticketTalkStops(d, r.Ticket.PRs, r.URL, width, m.now, m.spin.View(), m.lookSince)
			})
		}, false},
		{tabNews, talk, func() []string {
			return m.tabStops(r.Key, tabNews, width, func() ([]string, []stop) { return m.newsStops(r, width) })
		}, false},
	}, width, height)
}

// paneTab: its pill's name, its content (built only when shown), whether
// it's a card joined to the pane's head
type paneTab struct {
	tab     int
	name    string
	content func() []string
	join    bool
}

func (m *model) pane(r *board.Row, tabs []paneTab, width, height int) string {
	shown := m.shownTab()
	for _, tab := range []int{tabDiff, tabNew} {
		tabs = append(tabs, paneTab{tab, m.codeName(r), func() []string { return m.diffContent(r, tab, width) }, false})
	}
	if m.jobsShown(r) {
		tabs = append(tabs, paneTab{tabJobs, m.agentName(r), func() []string { return m.jobsContent(r, width) }, false})
	}
	byTab := map[int]paneTab{tabAgent: {tabAgent, m.agentName(r), nil, false}}
	for _, t := range tabs {
		byTab[t.tab] = t
	}
	on, ok := byTab[shown]
	if !ok {
		on = tabs[0]
	}
	var ids []int
	for _, i := range m.tabOrder(r) {
		if _, ok := byTab[i]; ok {
			ids = append(ids, i)
		}
	}
	pills := m.tabBar(func(keys bool) []string {
		var pills []string
		for _, i := range ids {
			pills = append(pills, tabPill(i, byTab[i].name, i == on.tab, keys))
		}
		return pills
	}, ids, on.tab, width)
	head := m.rowHead(r, width)
	if on.tab == tabAgent {
		return m.paneBody(pills, head, false, m.agentContent(r, width), true, false, width, height)
	}
	return m.paneBody(pills, head, on.join, on.content(), false, codeTab(on.tab), width, height)
}

type facts []ui.Span

func (f *facts) add(parts ...ui.Span) {
	if len(*f) > 0 {
		*f = append(*f, lab(", "))
	}
	*f = append(*f, parts...)
}

func val(s string) ui.Span { return ui.Span{Text: s, Style: theme.Plain(), Url: ""} }
func lab(s string) ui.Span { return ui.Span{Text: s, Style: theme.Dim, Url: ""} }

func ticketTab(r *board.Row, d *ticketDetail, width int, now time.Time, spin string) []string {
	t := r.Ticket
	var out []string
	inner := max(width-4, 1)
	fact := func(parts ...ui.Span) { out = append(out, ui.MdWrap(parts, inner, "", "")...) }
	sep := theme.Dim.Render(" · ")

	var head []string
	for _, name := range []string{r.CI, r.Review} {
		if f, ok := faces[name]; ok {
			if name == r.CI {
				head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(strings.ToLower(t.State)))
			} else {
				head = append(head, f.style.Render(f.glyph+" "))
			}
		}
	}
	switch {
	case t.Unassigned || t.Assignee == "":
		head = append(head, theme.Dim.Render(glyphs.Unassigned+" "))
	case t.Assignee == "me":
		head = append(head, theme.Accent.Render(glyphs.Assignee+" me"))
	default:
		head = append(head, theme.Dim.Render(glyphs.Assignee+" ")+theme.Plain().Render(t.Assignee))
	}
	if t.Delegate != "" {
		head = append(head, sessionStyle(t.Session).Render(gAppUser+" ")+theme.Plain().Render(t.Delegate)+sessionSaid(t, now))
	}
	if len(t.Labels) > 0 {
		head = append(head, theme.Dim.Render(glyphs.Label+" ")+theme.Plain().Render(strings.Join(t.Labels, ", ")))
	}
	out = append(out, ui.Cut(strings.Join(head, sep), inner))

	var where facts
	add := where.add
	if t.Team != "" {
		add(val(t.Team))
	}
	if t.Project != "" {
		add(lab("project "), val(t.Project))
	}
	if t.Parent != "" {
		add(lab("part of "), ui.Span{Text: t.Parent, Style: theme.Plain(), Url: issueLink(r.URL, t.Parent)})
	}
	if len(where) > 0 {
		fact(where...)
	}
	where = nil
	if !t.Due.IsZero() {
		add(lab("due "), ui.Span{Text: t.Due.Format("Jan 2"), Style: dueStyle(t.Due, now, theme.Plain()), Url: ""})
	}
	if t.Estimate != "" {
		add(lab("estimate "), val(t.Estimate))
	}
	switch t.Cycle {
	case "yes":
		add(val("in the current cycle"))
	case "no":
		add(lab("not in the current cycle"))
	}
	if len(where) > 0 {
		fact(where...)
	}
	if t.Subs > 0 {
		parts := []ui.Span{lab("sub-issues "), val(fmt.Sprintf("%d of %d done", t.Done, t.Subs))}
		if t.Mine > 0 {
			parts = append(parts, lab(", "), val(fmt.Sprintf("%d yours open", t.Mine)))
		}
		fact(parts...)
	}
	// Its dates, each warmed by its age. Not known (a cache from before it
	// was listed): left out
	date := func(at time.Time) ui.Span { return ui.Span{Text: ago(at, now), Style: ageStyle(at, now), Url: ""} }
	var dates []ui.Span
	if !t.Created.IsZero() {
		dates = append(dates, lab("created "), date(t.Created), lab(", "))
	}
	if !t.Started.IsZero() {
		dates = append(dates, lab("started "), date(t.Started), lab(", "))
	}
	fact(append(dates, lab("updated "), date(r.Since))...)
	if d != nil && d.has() {
		var prs []string
		for _, a := range d.Issue.Attachments {
			if ref, n := pullRef(a.URL); n != "" { // a line each
				line := prGlyph(t.PRs[ref]) + " #" + n
				title := theme.Dim.Render(ui.Cut(a.Title, max(inner-ui.Width(line)-1, 1)))
				prs = append(prs, prGlyph(t.PRs[ref])+" "+ui.Hyperlink("#"+n+" "+title, a.URL))
			}
		}
		if len(prs) > 0 {
			out = append(append(out, ui.CardRule), prs...)
		}
		if tied := relationLines(d, r.URL, inner); len(tied) > 0 {
			out = append(append(out, ui.CardRule), tied...)
		}
	}
	card := out
	fetchedOK := d != nil && d.has()
	if fetchedOK {
		desc := []string{theme.Dim.Render("No description")}
		if s := strings.TrimSpace(d.Issue.Description); s != "" {
			desc = ui.Markdown(s, inner, theme.Plain())
		}
		card = append(append(card, ui.CardRule), desc...)
	}
	out = ui.CardBox(card, width)

	return append(out, ticketState(d, width, spin)...)
}

// relationLines: the tickets it's related to, a line each, those blocking it
// first; page: its own
func relationLines(d *ticketDetail, page string, inner int) []string {
	var out []string
	add := func(said string, list []relation) {
		for _, x := range list {
			if said == "" && x.Type != "related" && x.Type != "" { // duplicateOf: duplicate of
				said = lower(camelHump.ReplaceAllString(x.Type, " $0")) + " "
			}
			glyph := cmp.Or(faceGlyph(board.TicketFace(&board.Ticket{State: x.Status, Type: x.StatusType})), "  ")
			head := glyph + " " + theme.Dim.Render(said)
			title := theme.Dim.Render(ui.Cut(x.Title, max(inner-ui.Width(head)-ui.Width(x.ID)-1, 1)))
			out = append(out, head+ui.Hyperlink(x.ID+" "+title, issueLink(page, x.ID)))
		}
	}
	rel := d.Issue.Relations
	add("blocked by ", rel.BlockedBy)
	add("blocks ", rel.Blocks)
	for _, x := range rel.Related {
		add("", []relation{x})
	}
	return out
}

var camelHump = regexp.MustCompile(`[A-Z]`)

func ticketState(d *ticketDetail, width int, spin string) []string {
	switch {
	case d != nil && d.err != "" && !d.has():
		return underCard(ui.Wrap(d.err, width-4, theme.Red), width)
	case d == nil || d.at.IsZero() && !d.static:
		return underCard([]string{spin + theme.Blue.Render("fetching it from Linear")}, width)
	}
	return nil
}

// ticketTalk: a reply whose thread's start is not fetched: a card of its own
func ticketTalk(d *ticketDetail, width int, now time.Time, spin string, seen time.Time) []string {
	lines, _ := ticketTalkStops(d, nil, "", width, now, spin, seen)
	return lines
}

func ticketTalkStops(d *ticketDetail, prs map[string]string, page string, width int, now time.Time, spin string, seen time.Time) ([]string, []stop) {
	if out := ticketState(d, width, spin); out != nil {
		return out, nil
	}
	inner := max(width-4, 1)
	cards := eventCards(d, prs, page, inner, now)
	if len(cards) == 0 && len(d.Comments) == 0 {
		return ui.EmptyCard(glyphs.Comment, "No activity", width), nil
	}
	known := map[string]bool{}
	for _, c := range d.Comments {
		known[c.ID] = true
	}
	replies := map[string][]ticketComment{}
	for _, c := range d.Comments {
		if c.ParentID != "" && known[c.ParentID] {
			replies[c.ParentID] = append(replies[c.ParentID], c)
		}
	}
	told := func(c ticketComment) []string { // said since my previous look: marked new
		lines := saidLines(said{Author: c.Author.Name, Body: c.Body, At: c.CreatedAt}, inner, now, math.MaxInt)
		if c.Update {
			lines[0] += theme.Dim.Render(" · status update")
			if said, style := healthSaid(c.Health); said != "" {
				lines[0] += theme.Dim.Render(", ") + style.Render(said)
			}
		}
		lines[0] = ui.Cut(ackedHead(lines[0], c.Acked && !c.Mine, inner)+newSince(c.CreatedAt, seen, c.Mine), inner)
		if c.Sending {
			lines = append([]string{theme.Dim.Render(glyphs.Sending + " sending…")}, allDimmed(lines[1:])...)
		}
		if len(lines) > 1 { // its head ruled off, as a review thread's
			lines = slices.Insert(lines, 1, ui.CardRule)
		}
		return lines
	}
	for group, c := range d.Comments {
		if c.ParentID != "" && known[c.ParentID] {
			continue
		}
		reply := ticketThreadAnswer(d, c)
		lines := told(c)
		if c.ResolvedAt != nil {
			lines[0] = ui.Cut(lines[0]+theme.Dim.Render(" · "+glyphs.Checked+" resolved"), inner)
		}
		at := []stop{ticketStop(c, reply, page, 0, len(lines))}
		for _, r := range replies[c.ID] {
			lines = append(lines, ui.CardRule)
			from := len(lines)
			lines = append(lines, told(r)...)
			at = append(at, ticketStop(r, reply, page, from, len(lines)))
		}
		for i := range at {
			at[i].group = group
		}
		cards = append(cards, card{at: c.CreatedAt, lines: lines, stops: at})
	}
	slices.SortStableFunc(cards, func(a, b card) int { return a.at.Compare(b.at) })
	return drawnCards(cards, width)
}

var eventGlyphs = map[string]string{
	"created":            gNew,
	"assignee_change":    glyphs.Assignee,
	"delegate_change":    gAppUser,
	"label_change":       glyphs.Label,
	"project_change":     gProject,
	"lead_change":        glyphs.Assignee,
	"member_change":      glyphs.Assignee,
	"date_change":        glyphs.Due,
	"content_update":     glyphs.Changes,
	"name_change":        glyphs.Changes,
	"attachment_added":   glyphs.Paperclip,
	"title_change":       glyphs.Changes,
	"description_update": glyphs.Changes,
}

// eventCards: a ticket's changes, a line each, tied to the next. prs: its
// pull requests' states, as board.Ticket's; page: its own, "" not known
func eventCards(d *ticketDetail, prs map[string]string, page string, inner int, now time.Time) []card {
	var events []ticketEvent
	if i := d.Issue; !i.CreatedAt.IsZero() && i.CreatedBy != "" { // not told in its history
		events = append(events, ticketEvent{Kind: "created", By: i.CreatedBy, At: i.CreatedAt, Said: []string{"Created it"}})
	}
	var first string // the status the latest moves, told as one, began from
	for _, e := range d.History {
		if len(e.Said) == 0 || e.Said[0] == "" {
			continue
		}
		if n := len(events) - 1; n >= 0 && events[n].By == e.By && events[n].Kind == e.Kind && e.At.Sub(events[n].At) <= pushGap {
			if said := saidTogether(events[n].Said, e.Said, first); said != nil {
				events[n].Said, events[n].At = said, e.At
				continue
			}
		}
		if first = ""; moved(e) {
			first = e.Said[1]
		}
		events = append(events, e)
	}
	var cards []card
	for _, e := range events {
		mark, url := eventMark(d, prs, e)
		link := func(value string) string {
			switch {
			case url != "":
				return url
			case e.Kind != "label_change": // one may be named as a ticket is
				return issueLink(page, value)
			}
			return ""
		}
		said := eventSaid(e.Said, link)
		if e.By != "" {
			words := slices.Clone(e.Said)
			words[0] = lower(words[0][:1]) + words[0][1:]
			said = authorName(e.By, false) + " " + eventSaid(words, link)
		}
		c := eventCard("", said, e.At, nil, max(inner-5, 1), now) // its mark and dot before it
		c.mark, c.tied = mark, true
		cards = append(cards, c)
	}
	return cards
}

func moved(e ticketEvent) bool { return e.Kind == "status_change" && len(e.Said) > 3 }

// saidTogether: a change and the next of its kind as one; nil: they can't be.
// first: the status it was moved from, "" not a move
func saidTogether(was, next []string, first string) []string {
	if slices.Equal(was, next) { // a description saved again
		return was
	}
	if first != "" && len(next) > 3 {
		if to := next[3]; to != first {
			return []string{"Moved from ", first, " to ", to}
		}
		return []string{"Moved to ", next[1], ", then back to ", first}
	}
	one, many := strings.TrimSuffix(next[0], " "), strings.TrimSuffix(was[0], " ")
	if len(next) != 3 || next[2] != "" || was[len(was)-1] != "" || !strings.HasSuffix(one, " issue") && !strings.HasSuffix(one, " label") || strings.TrimSuffix(many, "s") != one {
		return nil
	}
	said := append(slices.Clone(was[:len(was)-1]), ", ", next[1], "")
	said[0] = one + "s "
	return said
}

// eventMark: the glyph of what it was changed to, in its color; url: the pull
// request it linked
func eventMark(d *ticketDetail, prs map[string]string, e ticketEvent) (mark, url string) {
	f := face{glyph: cmp.Or(eventGlyphs[e.Kind], gEvents), style: theme.Dim}
	switch {
	case moved(e):
		to := e.Said[3]
		if kind := d.States[to]; kind != "" {
			f = faces[board.TicketFace(&board.Ticket{State: to, Type: kind})]
		} else {
			f.glyph = gTicketTodo
		}
	case e.Kind == "priority_change" && len(e.Said) > 3:
		f = faces[strings.ReplaceAll(strings.ToUpper(e.Said[3]), " ", "_")]
	case e.Kind == "attachment_added" && len(e.Said) > 1:
		for _, a := range d.Issue.Attachments {
			if ref, _ := pullRef(a.URL); ref != "" && a.Title == e.Said[1] {
				return prGlyph(prs[ref]), a.URL
			}
		}
	}
	if f.glyph == "" { // a kind, a priority deck doesn't know
		f = face{glyph: gEvents, style: theme.Dim}
	}
	return f.style.Render(f.glyph + " "), ""
}

var issueID = regexp.MustCompile(`^[A-Z][A-Z0-9]*-[0-9]+$`)

// issueLink: the page of ticket id, in the workspace of the one at page; "":
// not known
func issueLink(page, id string) string {
	m := linearIssuePath.FindStringSubmatchIndex(page)
	if m == nil || !issueID.MatchString(id) {
		return ""
	}
	return page[:m[2]] + id
}

// eventSaid: link: what a value of its links to
func eventSaid(said []string, link func(string) string) string {
	var out strings.Builder
	for i, s := range said {
		if s = strings.Join(strings.Fields("|"+s+"|"), " "); i%2 == 0 { // on a line, the spaces around it kept
			out.WriteString(theme.Dim.Render(s[1 : len(s)-1]))
		} else {
			s = strings.TrimSpace(s[1 : len(s)-1])
			out.WriteString(ui.Hyperlink(theme.Past.Render(s), link(s)))
		}
	}
	return out.String()
}

func underCard(lines []string, width int) []string {
	out := []string{""}
	for _, l := range lines {
		out = append(out, strings.Repeat(" ", max((width-ui.Width(l))/2, 0))+l)
	}
	return out
}

// pullRef: a GitHub pull request page's repository and number, as
// owner/repo#number and number ("": not one)
func pullRef(url string) (string, string) {
	if m := pullPath.FindStringSubmatch(strings.TrimPrefix(url, "https://github.com")); m != nil {
		return m[1] + "#" + m[2], m[2]
	}
	return "", ""
}

func prGlyph(state string) string {
	glyph := glyphs.PullRequest
	switch state {
	case "DRAFT":
		glyph = glyphs.Draft
	case "MERGED":
		glyph = glyphs.Merged
	case "CLOSED":
		glyph = glyphs.PullClosed
	}
	return prStateStyle(state).Render(glyph + " ") // over the two cells kitty draws it
}

func prStateStyle(state string) lipgloss.Style {
	switch state {
	case "MERGED":
		return theme.Magenta
	case "OPEN":
		return theme.Green
	case "CLOSED":
		return theme.Red
	}
	return theme.Dim
}

func ageStyle(at, now time.Time) lipgloss.Style {
	switch age := now.Sub(at); {
	case age > 14*24*time.Hour:
		return theme.Red
	case age > 7*24*time.Hour:
		return theme.Yellow
	}
	return theme.Plain()
}

func dueStyle(due, now time.Time, far lipgloss.Style) lipgloss.Style {
	switch left := due.Sub(now); {
	case left < 0:
		return theme.Red
	case left < 48*time.Hour:
		return theme.Yellow
	}
	return far
}

// ticketContext: what an agent on the ticket is told of it, in its system
// prompt; its description and comments only when fetched
func ticketContext(r *board.Row, d *ticketDetail) string {
	t := r.Ticket
	var b strings.Builder
	fmt.Fprintf(&b, "You work on the Linear ticket %s (%s): %s.\n", t.ID, r.URL, t.Title)
	fmt.Fprintf(&b, "State %s, priority %s, team %s", t.State, faces[r.Review].word, cmp.Or(t.Team, "?"))
	if t.Project != "" {
		fmt.Fprintf(&b, ", project %s", t.Project)
	}
	if t.Parent != "" {
		fmt.Fprintf(&b, ", part of %s", t.Parent)
	}
	b.WriteString(".\n")
	if d != nil && d.has() {
		if desc := strings.TrimSpace(d.Issue.Description); desc != "" {
			fmt.Fprintf(&b, "Its description:\n%s\n", desc)
		}
		for _, c := range d.Comments {
			fmt.Fprintf(&b, "A comment by %s (%s):\n%s\n", cmp.Or(c.Author.Name, "someone"), c.CreatedAt.Format(time.RFC3339), c.Body)
		}
	} else {
		b.WriteString("Read it in full on Linear (its description, its comments): what is above is all deck knew.\n")
	}
	fmt.Fprintf(&b, "Name your branch tl/%s/<a few words of what it does>, and start the pull request's title with [%s].",
		strings.ToLower(t.ID), t.ID)
	return b.String()
}

func (m *model) spawnOnTicket(r *board.Row, prompt string) tea.Cmd {
	if r.Home == "" || !files.DirExists(r.Home) {
		m.say("No main checkout here for an agent to work in (see ~/.project)")
		return nil
	}
	return m.spawnFresh(r, mainCloneOf(r.Home), r.Ticket.ID, prompt, "AGENT_PR="+board.TicketKey(r.Ticket.ID),
		"AGENT_CONTEXT="+ticketContext(r, m.tickets[r.Ticket.ID]))
}

// mainCloneOf: the clone dir is a worktree of, or dir itself if a clone
func mainCloneOf(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if common := strings.TrimRight(string(out), "\n"); err == nil && common != "" {
		return filepath.Dir(common)
	}
	return dir
}

// spawnFresh: an agent for r (what: as the notes name it), on its first
// prompt, env added (AGENT_PR, AGENT_CONTEXT): in its own worktree of the
// clone home, at its default branch as on origin now (fetched first). Not
// one job at a time: its egg shows it's on its way, other keys keep working
func (m *model) spawnFresh(r *board.Row, home, what, prompt string, env ...string) tea.Cmd {
	m.spawnFor(r, prompt)
	env = append([]string{"AGENT_DIR=" + home}, env...)
	sh, key, asked := m.sh, r.Key, m.now
	return func() tea.Msg {
		unlock := lockClone(home)
		at, err := sh("git_fresh_default", home)
		unlock()
		if err != nil || at == "" {
			why := "no default branch"
			if err != nil {
				why = firstLine(err.Error())
			}
			return spawnMsg{key: key, at: asked, note: what + ": could not fetch origin: " + why}
		}
		return spawnMsg{key: key, at: asked, env: append(env, "AGENT_AT="+at), prompt: prompt}
	}
}

// spawnMsg: an agent to spawn for the row key, as asked at at, its clone
// fetched (prompt ""): failed, why
type spawnMsg struct {
	key          string
	at           time.Time
	env          []string
	prompt, note string
}

// notSpawned: the spawn begun at at, unless another one was since
func (m *model) notSpawned(key string, at time.Time) {
	if began, ok := m.spawns[key]; ok && began.Equal(at) {
		delete(m.spawns, key)
	}
}

func (m *model) gotSpawn(msg spawnMsg) {
	if msg.prompt == "" {
		m.notSpawned(msg.key, msg.at)
		m.failed("%s", msg.note)
		return
	}
	m.run(msg.env, "agent-spawn", msg.prompt)
}

var clones sync.Map

// lockClone: one fetch at a time in a clone (git locks its refs: two at
// once, one fails), returning its unlock
func lockClone(dir string) func() {
	mu, _ := clones.LoadOrStore(dir, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

func (m *model) startTicket(r *board.Row) tea.Cmd {
	if r.Session != "" {
		m.say("An agent is on it already (i: prompt it)")
		return nil
	}
	prompt := fmt.Sprintf("Start the Linear ticket %s (%s): %s. Read it and its comments, "+
		"explore the code it is about, then tell me your plan before changing anything.", r.Ticket.ID, r.URL, r.Ticket.Title)
	return m.toldAs(r, prompt, "deck: start "+r.Ticket.ID, m.spawnOnTicket(r, prompt))
}

func (m *model) promptTicket(r *board.Row) tea.Cmd {
	return m.openAgentAsk("agent on ", r.Ticket.ID, r.Home, func(text string) tea.Cmd {
		return m.spawnOnTicket(r, text)
	})
}

func sessionStyle(state string) lipgloss.Style {
	if f, ok := agentFaces[state]; ok {
		return f.style
	}
	return theme.Dim
}

// sessionSaid: a Linear agent's session on t, after its name: running
// for how long, done how long ago ("": none known)
func sessionSaid(t *board.Ticket, now time.Time) string {
	switch t.Session {
	case "running":
		return " " + sessionStyle(t.Session).Render("running") + theme.Dim.Render(" "+board.Span(now.Sub(t.SessionAt), true, false))
	case "done":
		return " " + sessionStyle(t.Session).Render("done") + theme.Dim.Render(" "+board.Span(now.Sub(t.SessionAt), false, false)+" ago")
	}
	return ""
}
