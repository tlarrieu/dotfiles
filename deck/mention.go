package main

import (
	"sort"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Mentions: the @ picker in a comment's prompt. GitHub: @login; Linear:
// @username, as its MCP's save_comment takes it. esc closes the list, the
// prompt stays open.

type person struct {
	handle string // after @: a login, or a Linear username (else their name)
	name   string
	insert string
	tier   int
	kind   string // "": a person; team; bot (GitHub's github.bots, Linear's agents).
}

var kindGlyphs = map[string]string{"": gAssignee, "team": gReviewTeam, "bot": gAppUser}

// tierNotes: the tiers' notes: in the thread, teammate (my teams on GitHub,
// the ticket's team on Linear), anyone.
var tierNotes = []string{"in the thread", "teammate", ""}

const mentionsShown = 8

// mentionsFor: who r's comments can mention. Lists kept without Linear's
// usernames are read again: a mention needs them.
func (m *model) mentionsFor(r *board.Row) (func() []person, tea.Cmd) {
	var read tea.Cmd
	if r.Ticket != nil {
		team, id := r.Ticket.Team, r.Ticket.ID
		if lines, _ := m.cachedList("members", team); team != "" && (lines == nil || !usernames(lines)) {
			read = m.readBehind("members", team)
		}
		return func() []person {
			lines, _ := m.cachedList("members", team)
			said := map[string]bool{}
			var comments []ticketComment
			if d := m.tickets[id]; d != nil {
				comments = d.Comments
				for _, c := range comments {
					said[lower(c.Author.Name)] = true
				}
			}
			return append(linearPeople(lines, said), outsiders(lines, comments)...)
		}, read
	}
	org, key := prOrg(r), detailKey(r)
	if lines, _ := m.cachedList(reviewersList, org); org != "" && lines == nil {
		read = m.readBehind(reviewersList, org)
	}
	return func() []person {
		lines, _ := m.cachedList(reviewersList, org)
		said := map[string]bool{}
		if d := m.details[key]; d != nil {
			for _, t := range d.Threads {
				said[lower(t.Author)] = true
				for _, c := range t.Comments {
					said[lower(c.Author)] = true
				}
			}
			for _, c := range d.Comments {
				said[lower(c.Author)] = true
			}
			for _, rv := range d.Reviews {
				said[lower(rv.Author)] = true
			}
		}
		return githubPeople(lines, said, org)
	}, read
}

// usernames: whether the kept members have usernames: a fourth field, added
// for mentions.
func usernames(lines []string) bool {
	for _, l := range lines {
		if l != "" {
			return strings.Count(l, "\t") >= 3
		}
	}
	return true
}

// linearPeople: a team's members, me left out, those who said something
// first. Mention: @ their username (a profile's link is no mention), else @
// their name, as text.
func linearPeople(lines []string, said map[string]bool) []person {
	var out []person
	for _, l := range lines {
		f := strings.Split(l, "\t") // id, name, whose, username
		if len(f) < 3 || f[0] == "" || f[2] == "yes" {
			continue
		}
		p := person{handle: f[1], name: f[1], insert: "@" + f[1], tier: 1}
		if f[2] == "agent" { // agents: delegated to, mentioned too
			p.kind = "bot"
		}
		if len(f) > 3 && f[3] != "-" && f[3] != "" {
			p.handle, p.insert = f[3], "@"+f[3]
		}
		if said[lower(f[1])] {
			p.tier = 0
		}
		out = append(out, p)
	}
	return out
}

// outsiders: who commented on a ticket, not of its team: mentioned by
// username, else by name. Me left out.
func outsiders(lines []string, comments []ticketComment) []person {
	members := map[string]bool{}
	for _, l := range lines {
		if f := strings.Split(l, "\t"); len(f) > 1 {
			members[lower(f[1])] = true
		}
	}
	var out []person
	for _, c := range comments {
		name := c.Author.Name
		if c.Mine || name == "" || members[lower(name)] {
			continue
		}
		members[lower(name)] = true
		p := person{handle: name, name: name, insert: "@" + name}
		if c.Author.Username != "" {
			p.handle, p.insert = c.Author.Username, "@"+c.Author.Username
		}
		out = append(out, p)
	}
	return out
}

// githubPeople: an org's people and teams, me left out, those who said
// something first. A team is mentioned as @org/slug.
func githubPeople(lines []string, said map[string]bool, org string) []person {
	var out []person
	for _, l := range lines {
		f := strings.Split(l, "\t") // kind, login (a team's slug), name, whose, bot
		if len(f) < 4 || f[0] != "user" && f[0] != "team" || f[3] == "me" {
			continue
		}
		p := person{handle: f[1], insert: "@" + f[1], tier: 2}
		switch {
		case f[0] == "team":
			p.kind, p.insert = "team", "@"+org+"/"+f[1]
		case len(f) > 4 && f[4] == "bot":
			p.kind = "bot"
		}
		if f[2] != f[1] {
			p.name = f[2]
		}
		switch {
		case said[lower(f[1])]:
			p.tier = 0
		case f[3] == "teammate", f[3] == "mine":
			p.tier = 1
		}
		out = append(out, p)
	}
	return out
}

// matching: people q matches, any case. Handle or name-word start first,
// then anywhere; by tier, then by handle.
func matching(people []person, q string) []person {
	q = lower(q)
	type hit struct {
		p     person
		score int
	}
	var hits []hit
	for _, p := range people {
		handle, name := lower(p.handle), lower(p.name)
		score := -1
		switch {
		case strings.HasPrefix(handle, q) || wordPrefix(name, q) || wordPrefix(handle, q):
			score = 0
		case strings.Contains(handle, q) || strings.Contains(name, q):
			score = 1
		}
		if score >= 0 {
			hits = append(hits, hit{p, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.p.tier != b.p.tier {
			return a.p.tier < b.p.tier
		}
		if a.score != b.score {
			return a.score < b.score
		}
		return lower(a.p.handle) < lower(b.p.handle)
	})
	out := make([]person, len(hits))
	for i, h := range hits {
		out[i] = h.p
	}
	return out
}

func wordPrefix(s, q string) bool {
	for _, word := range strings.FieldsFunc(s, func(r rune) bool { return !mentionRune(r) || r == '.' || r == '-' || r == '_' }) {
		if strings.HasPrefix(word, q) {
			return true
		}
	}
	return false
}

func mentionRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_'
}

// mentionAt: the @word the cursor ends, its position as "line:column" in
// runes. The @ must start a word: not an email's.
func (a *ask) mentionAt() (q, at string, ok bool) {
	return a.wordAt('@', mentionRune, 0)
}

func (a *ask) cursorLine() (line []rune, col int) {
	lines := strings.Split(a.input.Value(), "\n")
	row := a.input.Line()
	if row >= len(lines) {
		return nil, 0
	}
	li := a.input.LineInfo()
	line = []rune(lines[row])
	return line, min(li.StartColumn+li.ColumnOffset, len(line))
}

// wordAt: the word the cursor ends, after sigil (@, :), as mentionAt. The
// sigil starts a word: after a space, an opening bracket or quote; not an
// email's @, a time's :.
func (a *ask) wordAt(sigil rune, part func(rune) bool, least int) (q, at string, ok bool) {
	line, col := a.cursorLine()
	i := col
	for i > 0 && part(line[i-1]) {
		i--
	}
	if col-i < least || i == 0 || line[i-1] != sigil || i >= 2 && !unicode.IsSpace(line[i-2]) && !strings.ContainsRune("([{\"'", line[i-2]) {
		return "", "", false
	}
	return string(line[i:col]), itoa(a.input.Line()) + ":" + itoa(i-1), true
}

// mentions: people matching the @word the cursor ends. The pick goes back to
// the first when the word changes.
func (a *ask) mentions() []person {
	if a.people == nil {
		return nil
	}
	q, at, ok := a.mentionAt()
	if !ok || at != a.mentionShut { // esc's word is forgotten once left or gone
		a.mentionShut = ""
	}
	if !ok || at == a.mentionShut {
		return nil
	}
	if len(a.folks) == 0 {
		a.folks = a.people()
	}
	if at+q != a.mentionQ {
		a.mentionQ, a.mentionSel = at+q, 0
	}
	found := matching(a.folks, q)
	found = found[:min(len(found), mentionsShown)]
	a.mentionSel = min(a.mentionSel, max(len(found)-1, 0))
	return found
}

// mentionKey: keys with the list open: moving, picking, closing. Reports
// whether handled.
func (a *ask) mentionKey(msg tea.KeyMsg) bool {
	found := a.mentions()
	if len(found) == 0 {
		return false
	}
	switch msg.String() {
	case "ctrl+n", "down":
		a.mentionSel = min(a.mentionSel+1, len(found)-1)
	case "ctrl+p", "up":
		a.mentionSel = max(a.mentionSel-1, 0)
	case "tab", "enter": // enter picks, never sends, while listed
		a.mention(found[a.mentionSel])
	case "esc":
		_, a.mentionShut, _ = a.mentionAt()
	default:
		return false
	}
	return true
}

func (a *ask) mention(p person) {
	q, _, _ := a.mentionAt()
	for range len([]rune(q)) + 1 {
		a.input, _ = a.input.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	a.input.InsertString(p.insert + " ")
	a.fit()
}

func (a *ask) mentionLines(found []person, width int) []string {
	longest := 0
	for _, p := range found {
		longest = max(longest, w(p.handle)+1)
	}
	out := []string{""}
	for i, p := range found {
		handle := pad("@"+p.handle, longest)
		if i == a.mentionSel {
			handle = accent.Render(handle)
		}
		handle = dim.Render(kindGlyphs[p.kind]+" ") + handle
		about := p.name
		note := tierNotes[p.tier]
		if p.kind == "team" && p.tier == 1 {
			note = "my team"
		}
		if note != "" {
			about = strings.TrimPrefix(about+" · "+note, " · ")
		}
		line := handle + "  " + dim.Render(cut(about, max(width-longest-4, 1)))
		if i == a.mentionSel {
			line = shade(line, width, cursorRow)
		}
		out = append(out, line)
	}
	return out
}
