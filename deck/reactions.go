package main

import (
	"math"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Reactions: each comment's on its head, after when it was said (· 👍 2
// 🎉 1), mine in the accent, the others dimmed. In comment mode, + on the selected comment:
// GitHub's 8 reactions picked (1-8, or filtered), mine checked; picked, mine
// added, or taken back if it was (told "mine" in the picker). Shown at once, taken back if GitHub
// refuses (see talkChange). Linear's MCP reacts not: said

// reactionFaces: GitHub's reactions (see github.Reactions), in its order:
// its emoji, its name
var reactionFaces = []struct{ content, emoji, name string }{
	{"THUMBS_UP", "👍", "Thumbs up"}, {"THUMBS_DOWN", "👎", "Thumbs down"}, {"LAUGH", "😄", "Laugh"},
	{"HOORAY", "🎉", "Hooray"}, {"CONFUSED", "😕", "Confused"}, {"HEART", "❤️", "Heart"},
	{"ROCKET", "🚀", "Rocket"}, {"EYES", "👀", "Eyes"},
}

// reactionLine: rs on a line, in GitHub's order, width wide at most ("":
// none)
func reactionLine(rs []reaction, width int) string {
	var parts []string
	for _, f := range reactionFaces {
		for _, r := range rs {
			if r.Content != f.content || r.Count <= 0 {
				continue
			}
			style := dim
			if r.Mine {
				style = accent
			}
			parts = append(parts, f.emoji+" "+style.Render(strconv.Itoa(r.Count)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return cut(strings.Join(parts, "  "), width)
}

// headReactions: a comment's head, its reactions after it (none: as it
// was)
func headReactions(head string, rs []reaction) string {
	if l := reactionLine(rs, math.MaxInt); l != "" {
		return head + dim.Render(" · ") + l
	}
	return head
}

// reactionsOf: what's on id in d (a review thread's comment, a comment, a
// review's summary), where they're kept (nil: nothing there)
func reactionsOf(d *detail, id string) *[]reaction {
	if id == "" {
		return nil
	}
	for i := range d.Threads {
		t := &d.Threads[i]
		if t.Comment == id {
			return &t.Reactions
		}
		for j := range t.Comments {
			if t.Comments[j].ID == id {
				return &t.Comments[j].Reactions
			}
		}
	}
	for i := range d.Comments {
		if d.Comments[i].ID == id {
			return &d.Comments[i].Reactions
		}
	}
	for i := range d.Reviews {
		if d.Reviews[i].ID == id {
			return &d.Reviews[i].Reactions
		}
	}
	return nil
}

// reacted: rs, mine of content added (add false: taken back)
func reacted(rs []reaction, content string, add bool) []reaction {
	out := slices.Clone(rs)
	for i := range out {
		if out[i].Content != content || out[i].Mine == add {
			continue
		}
		out[i].Mine = add
		if add {
			out[i].Count++
		} else {
			out[i].Count--
		}
		if out[i].Count <= 0 {
			out = slices.Delete(out, i, i+1)
		}
		return out
	}
	if add {
		out = append(out, reaction{Content: content, Count: 1, Mine: true})
	}
	return out
}

// talkReact: + on s: GitHub's reactions picked, mine checked; the one
// picked, mine added, else taken back
func (m *model) talkReact(r *board.Row, s stop) tea.Cmd {
	if r.Ticket != nil {
		m.say("Linear's MCP can't react to a ticket's comments")
		return nil
	}
	d := m.details[detailKey(r)]
	if s.react == "" || d == nil || reactionsOf(d, s.react) == nil {
		m.say("Nothing to react to there")
		return nil
	}
	mine := map[string]bool{}
	for _, rc := range *reactionsOf(d, s.react) {
		mine[rc.Content] = rc.Mine
	}
	var items []pickItem
	for i, f := range reactionFaces {
		it := pickItem{label: f.emoji + " " + f.name, value: f.content, glyph: dim.Render(itoa(i+1) + " ")}
		if mine[f.content] {
			it.note = "mine"
		}
		items = append(items, it)
	}
	id, what := s.react, talkWhat(r)
	m.picker = newPicker(r, headed("reaction on ", what), items, false, func(chosen []pickItem) tea.Cmd {
		content, name := chosen[0].value, chosen[0].label
		add := !mine[content]
		set := func(to bool) func(*detail) {
			return func(d *detail) {
				if rs := reactionsOf(d, id); rs != nil {
					*rs = reacted(*rs, content, to)
				}
			}
		}
		done := what + ": " + name + " added"
		if !add {
			done = what + ": " + name + " taken back"
		}
		return m.talkChange(r, set(add), set(!add), done, "github_react", id, content, strconv.FormatBool(add))
	})
	m.picker.keyed = true
	return nil
}
