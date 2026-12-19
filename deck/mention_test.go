package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// @ in a pull request's comment: its organization's people matching, the
// conversation's first, my teammates next (me never); ctrl+n moving, tab
// writing the one picked, esc closing the list alone; an email's @ none
func TestMentionGitHub(t *testing.T) {
	m, _ := demoModel(t)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	m.keepList(reviewersList, prOrg(r), teamList{[]string{
		"team\tdevs\tDevs\tmine\t-",
		"user\tme1\tMe\tme\t-",
		"user\tbobby\tBobby Tables\tteammate\t-",
		"user\tbob\tBob Martin\t-\t-",
		"user\tbea\tBéatrice\t-\t-",
		"user\tzed\tBo Zed\t-\t-",
	}, time.Now()}, false)
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C") // (a new comment)
	typed(m, "Thanks @b")
	view := ansi.Strip(m.viewAsk(120, 40))
	bob, bobby, zed := strings.Index(view, "@bob "), strings.Index(view, "@bobby"), strings.Index(view, "@zed")
	if bob < 0 || bobby < bob || zed < bobby || strings.Contains(view, "@me1") || strings.Contains(view, "@devs") ||
		!strings.Contains(view, "in the thread") {
		t.Fatalf("list:\n%s", view)
	}
	press(m, "ctrl+n", "tab")
	if v := m.ask.input.Value(); v != "Thanks @bobby " {
		t.Fatalf("written: %q", v)
	}
	typed(m, "and @z")
	press(m, "esc")
	if m.ask == nil || len(m.ask.mentions()) != 0 {
		t.Fatal("esc: the prompt closed, or the list not")
	}
	typed(m, "e")
	if len(m.ask.mentions()) != 0 {
		t.Error("closed, open again typing on")
	}
	press(m, "backspace", "backspace", "backspace") // (the @word gone)
	typed(m, "@b")
	if len(m.ask.mentions()) == 0 {
		t.Error("closed once, an @ anew there: not listed again")
	}
	press(m, "esc", "backspace", "backspace")
	typed(m, "@z")
	typed(m, " me@b")
	if len(m.ask.mentions()) != 0 {
		t.Error("an email's @: listed")
	}
	press(m, "esc")
	if m.ask != nil {
		t.Error("esc, no list: the prompt open still")
	}
}

// @ in a ticket's comment: its team's members, those who commented first;
// picked, @ their username (Linear's mention); no username kept, @
// their name, the members read again
func TestMentionLinear(t *testing.T) {
	m, s := demoModel(t)
	r := m.visible[pickKey(t, m, "linear:INV-31")]
	m.keepList("members", r.Ticket.Team, teamList{[]string{
		"u0\tMe\tyes\tme",
		"u1\tCarol\t-\tcarol",
		"u2\tCamille Roy\t-\tcamille",
	}, time.Now()}, false)
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C") // (a new comment)
	typed(m, "@c")
	found := m.ask.mentions()
	if len(found) != 2 || found[0].handle != "carol" || found[0].tier != 0 {
		t.Fatalf("found: %+v", found)
	}
	press(m, "enter") // (picks, as tab: never sends while listed)
	if m.ask == nil || m.ask.input.Value() != "@carol " {
		t.Fatalf("sent, or written: %+v", m.ask)
	}
	press(m, "esc")
	m.keepList("members", r.Ticket.Team, teamList{[]string{"u1\tCarol\t-"}, time.Now()}, false)
	s.called = nil
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C") // (a new comment)
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_members") {
		t.Errorf("not read again: %q", s.called)
	}
	if p := linearPeople([]string{"u1\tCarol\t-"}, nil); len(p) != 1 || p[0].insert != "@Carol" {
		t.Errorf("no username: %+v", p)
	}
}

func TestMatching(t *testing.T) {
	people := []person{{handle: "xbob", tier: 0}, {handle: "alice", name: "Alice Bobet", tier: 1}, {handle: "bob", tier: 1}}
	var got []string
	for _, p := range matching(people, "BOB") {
		got = append(got, p.handle)
	}
	if strings.Join(got, " ") != "xbob alice bob" && strings.Join(got, " ") != "xbob bob alice" {
		t.Errorf("%q", got)
	}
}

// Each one to mention after its glyph: a person, a team (mentioned as
// @org/slug), a bot
func TestMentionKinds(t *testing.T) {
	m, _ := demoModel(t)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	m.keepList(reviewersList, prOrg(r), teamList{[]string{
		"team\tdevs\tDevs\tmine\t-",
		"user\tdeb\tDeborah\tteammate\t-",
		"user\tdepbot\tdepbot\t-\tbot",
	}, time.Now()}, false)
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	typed(m, "@de")
	view := ansi.Strip(m.viewAsk(120, 40))
	for _, want := range []string{gReviewTeam + " @devs", "Devs · my team", gAssignee + " @deb", gAppUser + " @depbot"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, view)
		}
	}
	typed(m, "v")
	press(m, "tab")
	if v := m.ask.input.Value(); v != "@acme/devs " {
		t.Errorf("a team written as %q", v)
	}
}

// A ticket's commenters out of its team's members (someone of support's
// on one of mine): listed too, in the thread, by their username (else
// their name); its members once, me never
func TestTicketOutsidersMentioned(t *testing.T) {
	members := []string{"u1\tBob Durand\t-\tbob", "u2\tDave Leroy\tyes\tdave"}
	comment := func(name, username string, mine bool) ticketComment {
		var c ticketComment
		c.Author.Name, c.Author.Username, c.Mine = name, username, mine
		return c
	}
	comments := []ticketComment{comment("Carol Petit", "carol.petit", false), comment("Bob Durand", "bob", false),
		comment("Carol Petit", "carol.petit", false), comment("Dave Leroy", "dave", true), comment("Ann Old", "", false)}
	said := map[string]bool{"carol petit": true, "bob durand": true, "ann old": true}
	people := append(linearPeople(members, said), outsiders(members, comments)...)
	found := matching(people, "carol")
	if len(found) != 1 || found[0].insert != "@carol.petit" || found[0].tier != 0 {
		t.Fatalf("carol: %+v", found)
	}
	if found := matching(people, "ann"); len(found) != 1 || found[0].insert != "@Ann Old" {
		t.Errorf("no username, by name: %+v", found)
	}
	n := 0
	for _, p := range people {
		if p.name == "Bob Durand" {
			n++
		}
		if p.name == "Dave Leroy" {
			t.Errorf("me listed: %+v", p)
		}
	}
	if n != 1 {
		t.Errorf("a member listed %d times", n)
	}
}
