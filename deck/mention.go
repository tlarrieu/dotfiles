package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/ui"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Mentions: the @ picker in a comment's prompt. GitHub: @login; Linear:
// @username, as its MCP's save_comment takes it.

var kindGlyphs = map[string]string{"": glyphs.Assignee, "team": gReviewTeam, "bot": gAppUser}

// tierNotes: the tiers' notes: in the thread, teammate (my teams on GitHub,
// the ticket's team on Linear), anyone.
var tierNotes = []string{"in the thread", "teammate", ""}

// mentioned: kind: "" a person; team; bot (GitHub's github.bots, Linear's
// agents)
func mentioned(p ui.Person, kind string) ui.Person {
	p.Icon, p.Note = kindGlyphs[kind], tierNotes[p.Rank]
	if kind == "team" && p.Rank == 1 {
		p.Note = "my team"
	}
	return p
}

// mentionsFor: who r's comments can mention. Lists kept without Linear's
// usernames are read again: a mention needs them.
func (m *model) mentionsFor(r *board.Row) (func() []ui.Person, tea.Cmd) {
	var read tea.Cmd
	if onLinear(r) {
		team := linearTeam(r)
		if lines, _ := m.cachedList("members", team); team != "" && (lines == nil || !usernames(lines)) {
			read = m.readBehind("members", team)
		}
		return func() []ui.Person {
			lines, _ := m.cachedList("members", team)
			said := map[string]bool{}
			var comments []ticketComment
			if d := m.linearTalk(r); d != nil {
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
	return func() []ui.Person {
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
func linearPeople(lines []string, said map[string]bool) []ui.Person {
	var out []ui.Person
	for _, l := range lines {
		f := strings.Split(l, "\t") // id, name, whose, username
		if len(f) < 3 || f[0] == "" || f[2] == "yes" {
			continue
		}
		p := ui.Person{Handle: f[1], Name: f[1], Insert: "@" + f[1], Rank: 1}
		kind := ""
		if f[2] == "agent" { // agents: delegated to, mentioned too
			kind = "bot"
		}
		if len(f) > 3 && f[3] != "-" && f[3] != "" {
			p.Handle, p.Insert = f[3], "@"+f[3]
		}
		if said[lower(f[1])] {
			p.Rank = 0
		}
		out = append(out, mentioned(p, kind))
	}
	return out
}

// outsiders: who commented on a ticket, not of its team: mentioned by
// username, else by name. Me left out.
func outsiders(lines []string, comments []ticketComment) []ui.Person {
	members := map[string]bool{}
	for _, l := range lines {
		if f := strings.Split(l, "\t"); len(f) > 1 {
			members[lower(f[1])] = true
		}
	}
	var out []ui.Person
	for _, c := range comments {
		name := c.Author.Name
		if c.Mine || name == "" || members[lower(name)] {
			continue
		}
		members[lower(name)] = true
		p := ui.Person{Handle: name, Name: name, Insert: "@" + name}
		if c.Author.Username != "" {
			p.Handle, p.Insert = c.Author.Username, "@"+c.Author.Username
		}
		out = append(out, mentioned(p, ""))
	}
	return out
}

// githubPeople: a team is mentioned as @org/slug.
func githubPeople(lines []string, said map[string]bool, org string) []ui.Person {
	var out []ui.Person
	for _, l := range lines {
		f := strings.Split(l, "\t") // kind, login (a team's slug), name, whose, bot
		if len(f) < 4 || f[0] != "user" && f[0] != "team" || f[3] == "me" {
			continue
		}
		p := ui.Person{Handle: f[1], Insert: "@" + f[1], Rank: 2}
		kind := ""
		switch {
		case f[0] == "team":
			kind, p.Insert = "team", "@"+org+"/"+f[1]
		case len(f) > 4 && f[4] == "bot":
			kind = "bot"
		}
		if f[2] != f[1] {
			p.Name = f[2]
		}
		switch {
		case said[lower(f[1])]:
			p.Rank = 0
		case f[3] == "teammate", f[3] == "mine":
			p.Rank = 1
		}
		out = append(out, mentioned(p, kind))
	}
	return out
}
