package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Comment mode: c on the Discussion tab puts a cursor on its comments,
// the first in sight (none: a new comment written instead; esc: off;
// another row, another tab: off too); c again at once (cc, within
// ccWithin), on my latest, edited. j, k the next comment, the previous
// one; J, K the next thread, the previous one (a review's summary, a
// comment on its own: a thread of its own); gg, G the first, the last.
// Resolved threads, hidden comments passed (see talkable).
// The tab scrolled to keep it in sight, and only then. On it: c a reply
// (in its thread a draft of my pending review, see draftReply; else
// quoting it, posted), mine edited instead; C a new comment (as off the
// mode, see newComment); x a draft of mine deleted (confirmed), a posted
// comment of mine deleted or not (picked, see pickMine), else its review
// thread resolved (unresolved), else it hidden on GitHub, its reason
// picked (shown again), y its link copied, o opened. A resolved
// thread, a hidden comment: folded, but under the cursor. + a reaction
// (see reactions.go). The selected comment framed: its borders
// in the accent, centered as the cursor moves (the eyes kept
// where they are). What the tab doesn't scroll, j, k don't either: they move
// the cursor alone

// stop: a comment the cursor stops on, in a tab's lines: its lines (from,
// to), its thread's group (J, K), its card's inside (full: the card's
// lines'; else left, right: the columns outside it, either side, its
// borders the last of them: see framed), what acts on it
type stop struct {
	from, to    int
	group       int
	full        bool
	left, right int
	key         string  // its comment's id: the cursor on it again, the tab built anew
	reply       answer  // what c answers (zero: nothing, why tells)
	edit        *answer // C's (nil: not mine)
	url         string  // its own page
	why         string  // why there's no reply ("": nothing to say)
	// x's: the review thread it's in, to resolve (resolved: to unresolve);
	// else what it is, to hide (hidden: to show again)
	resolve, hide    string
	resolved, hidden bool
	react            string // what + reacts to (a comment's id, a review's)
	drop             string // x's first: a draft of mine, deleted (its id)
	del              string // x's next: a comment of mine, posted, deleted or not (see pickMine)
	unsent           string // a draft left in its box (its key, see talkDrafts): c back in it, x discarding it
	fold             string // what's unfolded while the cursor's on it (see talkOpen): a resolved thread's id, a hidden comment's
	note             int    // a note on an agent's work (its id, see worknotes.go): c writing it anew, x dropping it
}

// shifted: stops, n lines down
func shifted(stops []stop, n int) []stop {
	for i := range stops {
		stops[i].from += n
		stops[i].to += n
	}
	return stops
}

// grouped: stops, a thread's (one group), the next group's after
func grouped(stops []stop, group *int) []stop {
	for i := range stops {
		stops[i].group = *group
	}
	*group++
	return stops
}

// boxed: a card's stops, as cardBox draws its lines at n: a line down (its
// top border), their columns past its border and margin
func boxed(stops []stop, n int) []stop {
	for i := range stops {
		if stops[i].full {
			stops[i].left, stops[i].right = 1, 1
		} else {
			stops[i].left += 2
			stops[i].right += 2
		}
	}
	return shifted(stops, n+1)
}

// threadStop: the stop on t's comment i (0: its first, then its replies),
// lines from, to, its card's inside's columns left, right (see stop)
func threadStop(t thread, i, from, to, left, right int) stop {
	if t.Note > 0 { // (deck's own: nothing of GitHub's)
		return stop{from: from, to: to, left: left, right: right, key: "note\x00" + itoa(t.Note), note: t.Note}
	}
	s := stop{from: from, to: to, left: left, right: right, key: t.Comment, url: t.URL}
	if i > 0 && i <= len(t.Comments) {
		c := t.Comments[i-1]
		s.key, s.url = c.ID, cmp.Or(c.URL, t.URL)
	}
	s.key = cmp.Or(s.key, t.ID)
	switch {
	case t.Draft:
		s.why = "In my pending review: r to change it, v to submit it"
	case t.ID == "":
		s.why = "Nothing to reply in there"
	default:
		s.reply = threadAnswer(t)
	}
	if a, ok := threadMine(t, i); ok {
		s.edit = &a
	}
	if !t.Draft && t.ID != "" {
		s.resolve, s.resolved = t.ID, t.Resolved
	}
	if i == 0 && !t.Draft || i > 0 && i <= len(t.Comments) && !t.Comments[i-1].Draft { // (a draft's: GitHub's not yet)
		s.react = s.key
	}
	switch {
	case i == 0 && t.Draft && t.Mine && t.Comment != "":
		s.drop = t.Comment
	case i > 0 && i <= len(t.Comments) && t.Comments[i-1].Draft && t.Comments[i-1].Mine && t.Comments[i-1].ID != "":
		s.drop = t.Comments[i-1].ID
	}
	if a, ok := threadMine(t, i); ok && s.drop == "" && !t.Draft {
		s.del = a.edit
	}
	if t.Resolved {
		s.fold = t.ID
	}
	return s
}

// saidStop: the stop on a review's summary, a conversation's comment:
// lines from, to, in a card of its own lines
func saidStop(id, author, state, body, url string, bot, mine bool, at time.Time, from, to int) stop {
	s := stop{from: from, to: to, full: true, key: id, url: url, hide: id, react: id}
	if a, ok := toldAnswer(author, body, bot, at); ok {
		s.reply = a
	} else {
		s.why = "Nothing said to answer"
	}
	if a, ok := saidMine(id, body, mine, at); ok {
		s.edit = &a
		if state == "" { // (a conversation's; a review's summary GitHub won't delete)
			s.del = id
		}
	}
	return s
}

// hiddenStop: the stop on what's hidden on GitHub (its line): its link
// alone, nothing to answer
func hiddenStop(h review) stop {
	return stop{from: 0, to: 1, full: true, key: h.ID, url: h.URL, why: "Hidden on GitHub: nothing to answer", hide: h.ID, hidden: true, fold: h.ID}
}

// ticketStop: the stop on a ticket's comment c, in the thread reply
// answers, lines from, to; its link off page (see commentLink)
func ticketStop(c ticketComment, reply answer, page string, from, to int) stop {
	s := stop{from: from, to: to, full: true, key: c.ID, url: commentLink(page, c.ID), reply: reply}
	if c.Mine && c.ID != "" {
		mine := mineToEdit(c.ID, c.Body, c.CreatedAt)
		s.edit = &mine
	}
	return s
}

// commentLink: a Linear comment's page: its ticket's (page), the first
// part of its id the anchor, as Linear links them ("": not known)
func commentLink(page, id string) string {
	if page == "" || id == "" {
		return page
	}
	short, _, _ := strings.Cut(id, "-")
	return page + "#comment-" + short
}

// tabStops: tabBuilt's lines, its stops those the pane shows (see
// paneStops)
func (m *model) tabStops(row string, tab, width int, build func() ([]string, []stop)) []string {
	lines, stops := m.tabBuilt(row, tab, width, build)
	m.paneStops = stops
	return lines
}

// talkCursor: comment mode's: its row and tab, the stop it's on (by its
// key, else where it was), whether to scroll to it as it's drawn
type talkCursor struct {
	row    string
	tab    int
	key    string
	at     int
	follow bool
	open   string    // the fold of the stop it's on (see stop.fold)
	since  time.Time // when c put it on (see ccWithin)
}

// ccWithin: c twice within it, cc: my latest comment edited, not the
// first in sight answered
const ccWithin = 300 * time.Millisecond

// talkOpen: what comment mode's cursor unfolds ("": nothing, the mode off)
func (m *model) talkOpen() string {
	if !m.talkOn() {
		return ""
	}
	return m.talk.open
}

// unfolded: threads, the resolved one open (its id) shown in full
func unfolded(threads []thread, open string) []thread {
	if open == "" {
		return threads
	}
	out := slices.Clone(threads)
	for i := range out {
		out[i].Unfolded = out[i].Resolved && out[i].ID == open
	}
	return out
}

// talkOn: whether comment mode is on, on the row and tab shown (another
// one shown: off)
func (m *model) talkOn() bool {
	if m.talk == nil {
		return false
	}
	r := m.selected()
	if m.peekOn != nil || !m.detailShown() || r == nil || r.Key != m.talk.row || m.shownTab() != m.talk.tab {
		m.talk = nil
		return false
	}
	return true
}

// talkAt: the stop the cursor is on (-1: none): by its key, else where it
// was (its comment gone)
func (m *model) talkAt() int {
	stops := m.paneStops
	if len(stops) == 0 {
		return -1
	}
	for i, s := range stops {
		if s.key != "" && s.key == m.talk.key {
			m.talk.at = i
			return i
		}
	}
	i := max(min(m.talk.at, len(stops)-1), 0)
	m.talk.at, m.talk.key = i, stops[i].key
	return i
}

// talkTo: the cursor on stop i, scrolled to as it's drawn
func (m *model) talkTo(i int) {
	if i < 0 || i >= len(m.paneStops) {
		return
	}
	m.talk.at, m.talk.key, m.talk.follow, m.talk.open = i, m.paneStops[i].key, true, m.paneStops[i].fold
}

// talkable: whether the cursor goes onto s: an open comment, a draft; a
// resolved thread's, a hidden one, not (folded: see stop.fold)
func talkable(s stop) bool { return s.fold == "" }

// talkStep: the next stop the cursor goes onto from at (dir 1), the
// previous (-1); none: at
func talkStep(stops []stop, at, dir int) int {
	for i := at + dir; i >= 0 && i < len(stops); i += dir {
		if talkable(stops[i]) {
			return i
		}
	}
	return at
}

// talkFirst: the first stop the cursor goes onto in group (-1: any group;
// none: -1)
func talkFirst(stops []stop, group int) int {
	return slices.IndexFunc(stops, func(s stop) bool { return talkable(s) && (group < 0 || s.group == group) })
}

// talkLast: the last stop the cursor goes onto (-1: none)
func talkLast(stops []stop) int {
	for i := len(stops) - 1; i >= 0; i-- {
		if talkable(stops[i]) {
			return i
		}
	}
	return -1
}

// enterTalk: c on the Discussion tab, comment mode on, on the first
// comment in sight (resolved, hidden ones passed, see talkable); none: a
// new comment
func (m *model) enterTalk() tea.Cmd {
	r := m.selected()
	tab := m.shownTab()
	if r == nil || !m.detailShown() || tab != tabDiscussion {
		return nil
	}
	first := talkFirst(m.paneStops, -1)
	if first < 0 {
		return m.newComment(r)
	}
	m.talk = &talkCursor{row: r.Key, tab: tab, since: time.Now()}
	for i, s := range m.paneStops {
		if talkable(s) && s.to > m.paneFrom && s.from < m.paneTo {
			first = i
			break
		}
	}
	m.talkTo(first)
	return nil
}

// talkKey: k in comment mode; ok false: not its (as outside it)
func (m *model) talkKey(k string) (tea.Cmd, bool) {
	if !m.talkOn() {
		return nil, false
	}
	at := m.talkAt()
	if at < 0 {
		m.talk = nil
		return nil, false
	}
	stops := m.paneStops
	s := stops[at]
	r := m.selected()
	switch k {
	case "esc":
		m.talk = nil
	case "j", "down": // (resolved, hidden ones passed: see talkable)
		m.talkTo(talkStep(stops, at, 1))
	case "k", "up":
		m.talkTo(talkStep(stops, at, -1))
	case "J": // the next thread's first
		for i := at + 1; i < len(stops); i++ {
			if stops[i].group != s.group && talkable(stops[i]) {
				m.talkTo(i)
				break
			}
		}
	case "K": // its thread's first, else the previous one's
		if first := talkFirst(stops, s.group); first >= 0 && first < at {
			m.talkTo(first)
		} else if prev := talkStep(stops, at, -1); prev != at {
			m.talkTo(talkFirst(stops, stops[prev].group))
		}
	case "G":
		if last := talkLast(stops); last >= 0 {
			m.talkTo(last)
		}
	case "c":
		if time.Since(m.talk.since) < ccWithin { // (cc: see ccWithin)
			return m.editLatest(r), true
		}
		return m.answerStop(r, s), true
	case "C":
		return m.newComment(r), true
	case "y":
		if s.url == "" {
			m.say("No link to copy there")
			return nil, true
		}
		clip, url := m.clip, s.url
		return func() tea.Msg {
			if err := clip(url); err != nil {
				return noteMsg{"Could not copy it: " + err.Error(), true}
			}
			return noteMsg{"Yanked " + url, false}
		}, true
	case "o":
		if s.url == "" {
			m.say("No page to open there")
			return nil, true
		}
		return m.browse(s.url, s.url), true
	case "x":
		return m.talkX(r, s), true
	case "+":
		return m.talkReact(r, s), true
	default:
		return nil, false
	}
	return nil, true
}

// hideReasons: why a comment's hidden, as the picker tells them, GitHub's
// classifier for each (see github.Hidings), as its details tell it once
// hidden (minimizedReason)
var hideReasons = []struct{ label, value, told string }{
	{"Outdated", "OUTDATED", "outdated"}, {"Resolved", "RESOLVED", "resolved"}, {"Duplicate", "DUPLICATE", "duplicate"},
	{"Off topic", "OFF_TOPIC", "off-topic"}, {"Spam", "SPAM", "spam"}, {"Abuse", "ABUSE", "abuse"},
	{"Low quality", "LOW_QUALITY", "low-quality"},
}

// talkX: x on s: my draft deleted; mine posted, deleted or not (see
// pickMine); else its review thread
// resolved, or unresolved; else it hidden (its reason picked), or shown
// again. Shown at once, taken back
// if it fails (see talkChange)
func (m *model) talkX(r *board.Row, s stop) tea.Cmd {
	what := talkWhat(r)
	switch {
	case s.unsent != "":
		m.dropUnsent(r, s)
		return nil
	case r.Ticket != nil:
		m.say("Linear's MCP can't resolve a ticket's threads")
		return nil
	case s.drop != "":
		return m.confirmDrop(r, s.drop)
	case s.del != "":
		return m.pickMine(r, s)
	case s.resolve != "":
		id, now := s.resolve, !s.resolved
		toggle := func(to bool) func(*detail) {
			return func(d *detail) {
				for i := range d.Threads {
					if d.Threads[i].ID == id {
						d.Threads[i].Resolved = to
					}
				}
			}
		}
		done := "resolved"
		if !now {
			done = "unresolved"
		} else if m.talk != nil { // (its first comment's stop: all the thread folds to, kept open under the cursor; line mode's: none)
			if t := m.threadOf(r, id); t != nil && t.Comment != "" {
				m.talk.key = t.Comment
			}
			m.talk.open = id
		}
		return m.talkChange(r, toggle(now), toggle(!now), what+": thread "+done, "github_resolve", id, strconv.FormatBool(now))
	case s.hidden:
		id, why := s.hide, ""
		if d := m.details[detailKey(r)]; d != nil {
			for _, h := range d.Hidden {
				if h.ID == id {
					why = h.Hidden
				}
			}
		}
		return m.talkChange(r, func(d *detail) { unhide(d, id) }, func(d *detail) { hide(d, id, why) }, what+": comment shown again", "github_hide", id, "")
	case s.hide != "":
		var items []pickItem
		for _, h := range hideReasons {
			items = append(items, pickItem{label: h.label, value: h.value, find: h.told})
		}
		id := s.hide
		m.picker = newPicker(r, headed("hide comment on ", rowRef(r)), items, false, func(chosen []pickItem) tea.Cmd {
			told := ""
			for _, h := range hideReasons {
				if h.value == chosen[0].value {
					told = h.told
				}
			}
			if m.talk != nil {
				m.talk.open = id
			}
			return m.talkChange(r, func(d *detail) { hide(d, id, told) }, func(d *detail) { unhide(d, id) }, what+": comment hidden ("+told+")",
				"github_hide", id, chosen[0].value)
		}).fixedChoices()
		return nil
	}
	m.say("%s", cmp.Or(s.why, "Nothing to resolve or hide there"))
	return nil
}

// threadOf: r's review thread id (nil: not known)
func (m *model) threadOf(r *board.Row, id string) *thread {
	if d := m.details[detailKey(r)]; d != nil {
		for i := range d.Threads {
			if d.Threads[i].ID == id {
				return &d.Threads[i]
			}
		}
	}
	return nil
}

// hide: what id is on d (a comment, a review's summary), hidden for why
// (its details' word for it); unhide: back where it was
func hide(d *detail, id, why string) {
	for i, c := range d.Comments {
		if c.ID == id {
			d.Comments = slices.Delete(slices.Clone(d.Comments), i, i+1)
			d.Hidden = append(slices.Clone(d.Hidden), review{ID: c.ID, Author: c.Author, Bot: c.Bot, Body: c.Body, At: c.At, Mine: c.Mine, Hidden: why, URL: c.URL})
			return
		}
	}
	for i, r := range d.Reviews {
		if r.ID == id {
			d.Reviews = slices.Delete(slices.Clone(d.Reviews), i, i+1)
			r.Hidden = why
			d.Hidden = append(slices.Clone(d.Hidden), r)
			return
		}
	}
}

func unhide(d *detail, id string) {
	for i, h := range d.Hidden {
		if h.ID != id {
			continue
		}
		d.Hidden = slices.Delete(slices.Clone(d.Hidden), i, i+1)
		if h.State == "" { // (a comment's: no state)
			d.Comments = append(slices.Clone(d.Comments), comment{ID: h.ID, Author: h.Author, Bot: h.Bot, Body: h.Body, At: h.At, Mine: h.Mine, URL: h.URL})
		} else {
			h.Hidden = ""
			d.Reviews = append(slices.Clone(d.Reviews), h)
		}
		return
	}
}

// talkChange: a change on r's pull request shown at once (apply, on its
// details), then made on GitHub (helper, its arguments); failing, taken
// back (undo), why told; else done told, its details fetched again (see
// gotCommented)
func (m *model) talkChange(r *board.Row, apply, undo func(*detail), done string, helper string, args ...string) tea.Cmd {
	d := m.details[detailKey(r)]
	if d == nil { // (forgotten since: what's typed not lost)
		undo(&detail{})
		m.warn("%s: not done: its details aren't there yet", talkWhat(r))
		return nil
	}
	apply(d)
	if m.talk != nil { // (the tab drawn anew: the cursor centered again)
		m.talk.follow = true
	}
	sh, key, row := m.sh, syncKey(r), r.Key
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		out, err := sh(helper, args...)
		if err != nil {
			why := firstLine(cmp.Or(strings.TrimSpace(out), err.Error()))
			return commentedMsg{key: key, row: row, note: talkWhat(r) + ": not done: " + why, failed: true, undo: func() { undo(d) }}
		}
		return commentedMsg{key: key, row: row, note: done, rerun: commentTrackers(r)}
	})
}

// talkReply: c on s: a reply in its thread, else a comment quoting it
func (m *model) talkReply(r *board.Row, s stop) tea.Cmd {
	if s.reply.thread == "" && s.reply.quote == "" {
		m.say("%s", cmp.Or(s.why, "Nothing to answer there"))
		return nil
	}
	return m.openReply(r, talkWhat(r), s.reply, s.key)
}

// answerStop: c on s (comment mode's, line mode's): mine edited, else
// answered (see talkReply), its box in the tab
func (m *model) answerStop(r *board.Row, s stop) tea.Cmd {
	if s.unsent != "" {
		return m.unsentStop(r, s)
	}
	if s.edit != nil {
		return m.openEdit(r, talkWhat(r), *s.edit, s.key)
	}
	return m.talkReply(r, s)
}

// editLatest: cc, the cursor on my latest comment, it edited; none: said
// so, the cursor where it is
func (m *model) editLatest(r *board.Row) tea.Cmd {
	m.talk.since = time.Time{} // (a third c: on what it's on)
	latest := -1
	for i, s := range m.paneStops {
		if s.edit != nil && talkable(s) && (latest < 0 || !s.edit.at.Before(m.paneStops[latest].edit.at)) {
			latest = i
		}
	}
	if latest < 0 {
		m.say("No comment of mine here")
		return nil
	}
	m.talkTo(latest)
	s := m.paneStops[latest]
	return m.openEdit(r, talkWhat(r), *s.edit, s.key)
}

// talkWhat: what r's discussion is, as a prompt names it (see discussion)
func talkWhat(r *board.Row) string {
	if r.Ticket != nil {
		return r.Ticket.ID
	}
	return detailRow(r).Label()
}

// talkFrame: content, the stop the cursor is on framed (a copy: the tab's
// cache as built); nil follow: not to scroll to
func (m *model) talkFrame(content []string) (out []string, follow *stop) {
	if !m.talkOn() {
		return content, nil
	}
	at := m.talkAt()
	if at < 0 {
		return content, nil
	}
	s := m.paneStops[at]
	out = append([]string(nil), content...)
	framed(out, s)
	if m.talk.follow {
		m.talk.follow = false
		return out, &s
	}
	return out, nil
}

// framed: the borders around s on lines drawn in the accent (not
// its card's dim one): its sides along its lines, the rules (its card's
// edges) right above and under it, from its left border to its right, the
// rules across it too
func framed(lines []string, s stop) {
	for i := max(s.from-1, 0); i <= min(s.to, len(lines)-1); i++ {
		width := w(lines[i])
		l, r := s.left-1, width-s.right // (its borders' columns)
		if l < 0 || r <= l {
			continue
		}
		if i < s.from || i == s.to || isRule(ansi.Cut(lines[i], l, r+1)) { // (a rule in it too: its head's, say)
			lines[i] = accentCols(lines[i], l, r+1)
			continue
		}
		lines[i] = accentCols(accentCols(lines[i], l, l+1), r, r+1)
	}
}

// isRule: whether a card's line, from border to border, is a rule across
// it (├───┤)
func isRule(cols string) bool {
	plain := ansi.Strip(cols)
	return strings.HasPrefix(plain, "├") && strings.HasSuffix(plain, "┤") && strings.Trim(plain, "├─┄┤") == "" // (┄: a draft's not sent, see unsentCard)
}

// accentCols: line, its columns from, to in the frame's accent (frameLit)
func accentCols(line string, from, to int) string {
	width := w(line)
	to = min(to, width)
	if from >= to {
		return line
	}
	return cutCols(line, 0, from) + "\x1b[0m" + frameLit.Render(ansi.Strip(cutCols(line, from, to))) + cutCols(line, to, width)
}

// talkScroll: the scroll centering s (its top in sight, taller than the
// window), in content n lines long shown room high (fromEnd: the scroll
// counted up from its end), top lines over it covered (what's above
// told, a file's head pinned)
func talkScroll(s stop, n, room, top int, fromEnd bool) int {
	height := s.to - s.from + 2 // (its frame's rules)
	start := s.from - 1 - max((room-height)/2, top)
	if fromEnd {
		return n - (start + room)
	}
	return start
}

// confirmDrop: x on a draft of mine (id): deleted once confirmed (y; n,
// esc: kept), at once on its tab (its thread with it, its first), back
// if GitHub won't
func (m *model) confirmDrop(r *board.Row, id string) tea.Cmd {
	d := m.details[detailKey(r)]
	if d == nil {
		return nil
	}
	var shown []said
	for _, t := range d.Threads {
		if t.Comment == id {
			shown = append(shown, said{Author: t.Author, Body: t.Body, At: t.At})
		}
		for _, c := range t.Comments {
			if c.ID == id {
				shown = append(shown, said{Author: c.Author, Body: c.Body, At: c.At})
			}
		}
	}
	what := talkWhat(r)
	var before []thread
	m.confirm = &confirm{about: syncKey(r), title: headed("delete draft on ", rowRef(r)), said: shown, yes: "Confirm", // (its title says it all)
		onYes: func() tea.Cmd {
			return m.talkChange(r, func(d *detail) { before, d.Threads = d.Threads, dropDraft(d.Threads, id) },
				func(d *detail) { d.Threads = before }, what+": draft deleted", "github_edit_draft", id, "") // (no body: deleted, see EditDraft)
		}}
	return nil
}

// pickMine: x on a comment of mine, posted (s): deleted for good once
// confirmed (y), or what x does on another's (its thread resolved, r;
// unresolved, u; it hidden, h; shown again, s), or neither (n, esc)
func (m *model) pickMine(r *board.Row, s stop) tea.Cmd {
	d := m.details[detailKey(r)]
	if d == nil {
		return nil
	}
	var or []confirmOr
	other := func(key, word string) {
		or = append(or, confirmOr{key: key, word: word, do: func() tea.Cmd {
			s.del = ""
			return m.talkX(r, s)
		}})
	}
	switch {
	case s.resolve != "" && s.resolved:
		other("u", "unresolve its thread")
	case s.resolve != "":
		other("r", "resolve its thread")
	case s.hidden:
		other("s", "show it again")
	case s.hide != "":
		other("h", "hide it")
	}
	id := s.del
	m.confirm = &confirm{about: syncKey(r), title: headed("delete comment on ", rowRef(r)),
		said: saidOf(d, id), yes: "Confirm", or: or, onYes: func() tea.Cmd { return m.deleteMine(r, id) }}
	return nil
}

// saidOf: the comment id on d (a thread's, a reply, the conversation's),
// as a confirmation shows it (none: nil)
func saidOf(d *detail, id string) []said {
	for _, t := range d.Threads {
		if t.Comment == id {
			return []said{{Author: t.Author, Body: t.Body, At: t.At}}
		}
		for _, c := range t.Comments {
			if c.ID == id {
				return []said{{Author: c.Author, Body: c.Body, At: c.At}}
			}
		}
	}
	for _, c := range d.Comments {
		if c.ID == id {
			return []said{{Author: c.Author, Body: c.Body, At: c.At}}
		}
	}
	return nil
}

// deleteMine: my comment id, posted, deleted for good: at once on its tab
// (a thread's first: the thread, its replies GitHub's to tell once
// fetched again), back if GitHub won't
func (m *model) deleteMine(r *board.Row, id string) tea.Cmd {
	var threads []thread
	var comments []comment
	return m.talkChange(r, func(d *detail) {
		threads, comments = d.Threads, d.Comments
		d.Threads = slices.DeleteFunc(dropDraft(d.Threads, id), func(t thread) bool { return t.Comment == id })
		d.Comments = slices.DeleteFunc(slices.Clone(d.Comments), func(c comment) bool { return c.ID == id })
	}, func(d *detail) { d.Threads, d.Comments = threads, comments }, talkWhat(r)+": comment deleted", "github_delete_comment", id)
}

// dropDraft: threads, my draft id gone (a thread's first: the thread), as
// a copy (the details' own kept, to take it back)
func dropDraft(threads []thread, id string) []thread {
	var out []thread
	for _, t := range threads {
		if t.Comment == id && t.Draft {
			continue
		}
		if i := slices.IndexFunc(t.Comments, func(c comment) bool { return c.ID == id }); i >= 0 {
			t.Comments = slices.Delete(slices.Clone(t.Comments), i, i+1)
			t.Replies = max(t.Replies-1, 0)
		}
		out = append(out, t)
	}
	return out
}
