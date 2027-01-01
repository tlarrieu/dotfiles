package main

import (
	"deck/board"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"math"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Shown at once, taken back if GitHub refuses. Linear's MCP can't react to a
// ticket's comments.

var reactionFaces = []struct{ content, emoji, name string }{
	{"THUMBS_UP", "👍", "Thumbs up"}, {"THUMBS_DOWN", "👎", "Thumbs down"}, {"LAUGH", "😄", "Laugh"},
	{"HOORAY", "🎉", "Hooray"}, {"CONFUSED", "😕", "Confused"}, {"HEART", "❤️", "Heart"},
	{"ROCKET", "🚀", "Rocket"}, {"EYES", "👀", "Eyes"},
}

func reactionLine(rs []pullrequest.Reaction, width int) string {
	var parts []string
	for _, f := range reactionFaces {
		for _, r := range rs {
			if r.Content != f.content || r.Count <= 0 {
				continue
			}
			style := theme.Dim
			if r.Mine {
				style = theme.Accent
			}
			parts = append(parts, f.emoji+" "+style.Render(strconv.Itoa(r.Count)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return ui.Cut(strings.Join(parts, "  "), width)
}

func headReactions(head string, rs []pullrequest.Reaction) string {
	if l := reactionLine(rs, math.MaxInt); l != "" {
		return head + theme.Dim.Render(" · ") + l
	}
	return head
}

// reactionsOf: id's reactions in d, where they're kept; nil: nothing there.
func reactionsOf(d *detail, id string) *[]pullrequest.Reaction {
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

func reacted(rs []pullrequest.Reaction, content string, add bool) []pullrequest.Reaction {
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
		out = append(out, pullrequest.Reaction{Content: content, Count: 1, Mine: true})
	}
	return out
}

func (m *model) talkReact(r *board.Row, s stop) {
	if onLinear(r) {
		m.say("Linear's MCP can't react to its comments")
		return
	}
	d := m.details[detailKey(r)]
	if d == nil || reactionsOf(d, s.react) == nil {
		m.say("Nothing to react to there")
		return
	}
	mine := map[string]bool{}
	for _, rc := range *reactionsOf(d, s.react) {
		mine[rc.Content] = rc.Mine
	}
	var items []ui.PickItem
	for _, f := range reactionFaces {
		it := ui.PickItem{Label: f.emoji + " " + f.name, Value: f.content}
		if mine[f.content] {
			it.Note = "mine"
		}
		items = append(items, it)
	}
	id := s.react
	m.picker = newPicker(r, headed("reaction on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		content := chosen[0].Value
		add := !mine[content]
		set := func(to bool) func(*detail) {
			return func(d *detail) {
				if rs := reactionsOf(d, id); rs != nil {
					*rs = reacted(*rs, content, to)
				}
			}
		}
		return m.talkChange(r, set(add), set(!add), "github_react", id, content, strconv.FormatBool(add))
	}).FixedChoices() // its digits: 1 👍
}
