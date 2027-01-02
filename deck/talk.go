package main

import (
	"cmp"
	"deck/board"
	"deck/pullrequest"
	"deck/ui"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Resolved threads and hidden comments are passed over, unless the cursor is
// on one.

// stop: a comment the cursor stops on: its lines (from, to), the columns
// outside its card (left, right).
type stop struct {
	from, to    int
	group       int
	full        bool
	left, right int
	key         string  // its comment's id: the cursor finds it again after a rebuild
	reply       answer  // what c answers; zero: nothing, why says
	edit        *answer // what C edits; nil: not mine
	url         string
	why         string // why there's no reply; "": nothing to say
	// x's: the review thread to resolve (resolved: to unresolve), else the
	// comment to hide (hidden: show again)
	resolve, hide    string
	resolved, hidden bool
	react            string // what + reacts to: a comment's id, a review's
	drop             string // x's first: a draft of mine, deleted
	del              string // x's next: a comment of mine, posted, deleted or not
	unsent           string // a draft left in its box: c back in it, x discards it
	fold             string // unfolded while the cursor's on it: a resolved thread's id, a hidden comment's
	note             int    // a note on an agent's work: c writes it anew, x drops it
}

func shifted(stops []stop, n int) []stop {
	for i := range stops {
		stops[i].from += n
		stops[i].to += n
	}
	return stops
}

func grouped(stops []stop, group *int) []stop {
	for i := range stops {
		stops[i].group = *group
	}
	*group++
	return stops
}

// boxed: a card's stops, n lines down (its top border)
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

// threadStop: the stop on t's comment i (0: its first, then its replies)
func threadStop(t thread, i, from, to, left, right int) stop {
	if t.note > 0 { // deck's own: nothing of GitHub's
		return stop{from: from, to: to, left: left, right: right, key: "note\x00" + itoa(t.note), note: t.note}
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
		s.reply = threadAnswer(t.Thread)
	}
	mine, isMine := threadMine(t.Thread, i)
	if isMine {
		s.edit = &mine
	}
	if !t.Draft && t.ID != "" {
		s.resolve, s.resolved = t.ID, t.Resolved
	}
	if i == 0 && !t.Draft || i > 0 && i <= len(t.Comments) && !t.Comments[i-1].Draft { // a draft's: GitHub's not yet
		s.react = s.key
	}
	switch {
	case i == 0 && t.Draft && t.Mine && t.Comment != "":
		s.drop = t.Comment
	case i > 0 && i <= len(t.Comments) && t.Comments[i-1].Draft && t.Comments[i-1].Mine && t.Comments[i-1].ID != "":
		s.drop = t.Comments[i-1].ID
	}
	if isMine && s.drop == "" && !t.Draft {
		s.del = mine.edit
	}
	if t.Resolved {
		s.fold = t.ID
	}
	return s
}

func saidStop(id, author, state, body, url string, bot, mine bool, at time.Time, from, to int) stop {
	s := stop{from: from, to: to, full: true, key: id, url: url, hide: id, react: id}
	if a, ok := toldAnswer(author, body, bot, at); ok {
		s.reply = a
	} else {
		s.why = "Nothing said to answer"
	}
	if a, ok := saidMine(id, body, mine, at); ok {
		s.edit = &a
		if state == "" { // a conversation's; a review's summary GitHub won't delete
			s.del = id
		}
	}
	return s
}

// hiddenStop: a hidden one on GitHub: its link alone, nothing to answer. A
// quiet one's too, but it can be hidden there
func hiddenStop(h pullrequest.Review) stop {
	if h.Hidden == "" {
		return stop{from: 0, to: 1, full: true, key: h.ID, url: h.URL, why: "Nothing to answer there", hide: h.ID, fold: h.ID}
	}
	return stop{from: 0, to: 1, full: true, key: h.ID, url: h.URL, why: "Hidden on GitHub: nothing to answer", hide: h.ID, hidden: true, fold: h.ID}
}

// ticketStop: a ticket's comment; its link off page
func ticketStop(c ticketComment, reply answer, page string, from, to int) stop {
	s := stop{from: from, to: to, full: true, key: c.ID, url: cmp.Or(c.URL, commentLink(page, c.ID)), reply: reply}
	if c.Mine && c.ID != "" {
		mine := mineToEdit(c.ID, c.Body, c.CreatedAt)
		s.edit = &mine
	}
	return s
}

// commentLink: the ticket's page, its id's first part the anchor, as Linear
// links them; "": not known
func commentLink(page, id string) string {
	if page == "" || id == "" {
		return page
	}
	short, _, _ := strings.Cut(id, "-")
	return page + "#comment-" + short
}

func (m *model) tabStops(row string, tab, width int, build func() ([]string, []stop)) []string {
	lines, stops := m.tabBuilt(row, tab, width, build)
	m.paneStops = stops
	return lines
}

// talkCursor: its stop found by its key, else where it was
type talkCursor struct {
	row    string
	tab    int
	key    string
	at     int
	follow bool
	open   string
	since  time.Time // when c put it on
}

// ccWithin: two c within it: cc, edits my latest comment, not a reply
const ccWithin = 300 * time.Millisecond

// talkOpen: what the search unfolds, else the cursor's stop; "": nothing,
// mode off
func (m *model) talkOpen() string {
	if open := m.searchOpen(); open != "" && (m.shownTab() == tabActivity || codeTab(m.shownTab())) {
		return open
	}
	if m.peekOn != nil {
		_, fold := m.peekComment()
		return fold
	}
	if !m.talkOn() {
		return ""
	}
	return m.talk.open
}

// thread: one as it's drawn: GitHub's, or a note of mine on an agent's work
type thread struct {
	pullrequest.Thread
	unfolded bool // resolved, shown in full all the same
	markOnly bool // its lines' bar alone, no card: a box open, a draft left
	toAgent  bool // markOnly: a note's lines
	note     int  // a note's id (0: GitHub's)
	noteSent bool // dimmed
}

// unfolded: open: the id of the resolved one shown in full ("": none)
func unfolded(threads []pullrequest.Thread, open string) []thread {
	out := make([]thread, len(threads))
	for i, t := range threads {
		out[i] = thread{Thread: t, unfolded: open != "" && t.Resolved && t.ID == open}
	}
	return out
}

// talkOn: comment mode on this row and tab only; another shown: off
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

// talkAt: -1: none. By its key, else where it was: its comment may be gone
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

func (m *model) talkTo(i int) {
	if i < 0 || i >= len(m.paneStops) {
		return
	}
	m.search.open = "" // the search's unfolding: folded again
	m.talk.at, m.talk.key, m.talk.follow, m.talk.open = i, m.paneStops[i].key, true, m.paneStops[i].fold
}

// talkable: not a resolved thread's or a hidden comment: they're folded
func talkable(s stop) bool { return s.fold == "" }

// talkStep: dir 1: the next stop, -1: the previous; none: at
func talkStep(stops []stop, at, dir int) int {
	for i := at + dir; i >= 0 && i < len(stops); i += dir {
		if talkable(stops[i]) {
			return i
		}
	}
	return at
}

// talkFirst: group -1: any group; none: -1
func talkFirst(stops []stop, group int) int {
	return slices.IndexFunc(stops, func(s stop) bool { return talkable(s) && (group < 0 || s.group == group) })
}

func talkLast(stops []stop) int {
	for i, s := range slices.Backward(stops) {
		if talkable(s) {
			return i
		}
	}
	return -1
}

// enterTalk: c on the first comment in sight; none: a new comment
func (m *model) enterTalk() tea.Cmd {
	r := m.selected()
	tab := m.shownTab()
	if r == nil || !m.detailShown() || !talkTab(tab) {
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

// talkKey: ok false: k not handled here, as outside the mode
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
	case "j", "down":
		m.talkTo(talkStep(stops, at, 1))
	case "k", "up":
		m.talkTo(talkStep(stops, at, -1))
	case "J":
		for i := at + 1; i < len(stops); i++ {
			if stops[i].group != s.group && talkable(stops[i]) {
				m.talkTo(i)
				break
			}
		}
	case "K":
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
		if time.Since(m.talk.since) < ccWithin {
			return m.editLatest(r), true
		}
		return m.answerStop(r, s), true
	case "d":
		return m.newComment(r), true
	case "y":
		if s.url == "" {
			m.say("No link to copy there")
			return nil, true
		}
		return m.copyLink(s.url), true
	case "o":
		if s.url == "" {
			m.say("No page to open there")
			return nil, true
		}
		return m.browse(s.url, s.url), true
	case "x":
		return m.talkX(r, s), true
	case "+":
		m.talkReact(r, s)
		return nil, true
	default:
		return nil, false
	}
	return nil, true
}

// hideReasons: GitHub's classifier per reason; minimizedReason tells it back
// once hidden
var hideReasons = []struct{ label, value, told string }{
	{"Outdated", "OUTDATED", "outdated"}, {"Resolved", "RESOLVED", "resolved"}, {"Duplicate", "DUPLICATE", "duplicate"},
	{"Off topic", "OFF_TOPIC", "off-topic"}, {"Spam", "SPAM", "spam"}, {"Abuse", "ABUSE", "abuse"},
	{"Low quality", "LOW_QUALITY", "low-quality"},
}

// talkX: x on s. Shown at once, taken back if GitHub fails.
func (m *model) talkX(r *board.Row, s stop) tea.Cmd {
	switch {
	case s.unsent != "":
		m.dropUnsent(r, s)
		return nil
	case onLinear(r):
		m.say("Linear's MCP can't resolve its threads")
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
		if now && m.talk != nil { // its first comment's stop: the thread folds to it, kept open under the cursor; line mode's: none
			if t := m.threadOf(r, id); t != nil && t.Comment != "" {
				m.talk.key = t.Comment
			}
			m.talk.open = id
		}
		return m.talkChange(r, toggle(now), toggle(!now), "github_resolve", id, strconv.FormatBool(now))
	case s.hidden:
		id, why := s.hide, ""
		if d := m.details[detailKey(r)]; d != nil {
			for _, h := range d.Hidden {
				if h.ID == id {
					why = h.Hidden
				}
			}
		}
		return m.talkChange(r, func(d *detail) { unhide(d, id) }, func(d *detail) { hide(d, id, why) }, "github_hide", id, "")
	case s.hide != "":
		var items []ui.PickItem
		for _, h := range hideReasons {
			items = append(items, ui.PickItem{Label: h.label, Value: h.value, Find: h.told})
		}
		id := s.hide
		m.picker = newPicker(r, headed("hide comment on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
			told := ""
			for _, h := range hideReasons {
				if h.value == chosen[0].Value {
					told = h.told
				}
			}
			if m.talk != nil {
				m.talk.open = id
			}
			return m.talkChange(r, func(d *detail) { hide(d, id, told) }, func(d *detail) { unhide(d, id) },
				"github_hide", id, chosen[0].Value)
		}).FixedChoices()
		return nil
	}
	m.say("%s", cmp.Or(s.why, "Nothing to resolve or hide there"))
	return nil
}

func (m *model) threadOf(r *board.Row, id string) *pullrequest.Thread {
	if d := m.details[detailKey(r)]; d != nil {
		for i := range d.Threads {
			if d.Threads[i].ID == id {
				return &d.Threads[i]
			}
		}
	}
	return nil
}

// hide: id on d (a comment or a review's summary) hidden for why; unhide:
// back where it was
func hide(d *detail, id, why string) {
	for i, h := range d.Hidden { // a quiet one
		if h.ID == id {
			d.Hidden = slices.Clone(d.Hidden)
			d.Hidden[i].Hidden = why
			return
		}
	}
	for i, c := range d.Comments {
		if c.ID == id {
			d.Comments = slices.Delete(slices.Clone(d.Comments), i, i+1)
			d.Hidden = append(slices.Clone(d.Hidden), pullrequest.Review{ID: c.ID, Author: c.Author, Bot: c.Bot, Body: c.Body, At: c.At, Mine: c.Mine, Hidden: why, URL: c.URL})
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
		if h.Quiet {
			d.Hidden = slices.Clone(d.Hidden)
			d.Hidden[i].Hidden = ""
			return
		}
		d.Hidden = slices.Delete(slices.Clone(d.Hidden), i, i+1)
		if h.State == "" { // a comment's: no state
			d.Comments = append(slices.Clone(d.Comments), pullrequest.Comment{ID: h.ID, Author: h.Author, Bot: h.Bot, Body: h.Body, At: h.At, Mine: h.Mine, URL: h.URL})
		} else {
			h.Hidden = ""
			d.Reviews = append(slices.Clone(d.Reviews), h)
		}
		return
	}
}

// talkChange: shown at once on the details, then made on GitHub; failing,
// undone and why told. Then the details are fetched again.
func (m *model) talkChange(r *board.Row, apply, undo func(*detail), helper string, args ...string) tea.Cmd {
	d := m.details[detailKey(r)]
	if d == nil { // forgotten since: what's typed not lost
		undo(&detail{})
		m.warn("%s: not done: its details aren't there yet", talkWhat(r))
		return nil
	}
	apply(d)
	if m.talk != nil { // the tab drawn anew: the cursor centered again
		m.talk.follow = true
	}
	touched := m.touch(detailKey(r))
	var unsee, unanswer func()
	if helper == "github_comment" || helper == "github_draft_reply" { // answered: its news read
		unsee = m.seeNow(r)
	}
	if helper == "github_comment" {
		unanswer = m.answerNow(r)
	}
	sh := m.sh
	return m.postOn(touched, r, func() (string, error) { return sh(helper, args...) }, talkWhat(r)+": not done: ",
		undoing(func() { undo(d) }, unsee, unanswer), unanswer != nil)
}

// talkReply: a reply in its thread, else a comment quoting it
func (m *model) talkReply(r *board.Row, s stop) tea.Cmd {
	if s.reply.thread == "" && s.reply.quote == "" {
		m.say("%s", cmp.Or(s.why, "Nothing to answer there"))
		return nil
	}
	return m.openReply(r, talkWhat(r), s.reply, s.key)
}

func (m *model) answerStop(r *board.Row, s stop) tea.Cmd {
	if s.unsent != "" {
		return m.unsentStop(r, s)
	}
	if s.edit != nil {
		return m.openEdit(r, talkWhat(r), *s.edit, s.key)
	}
	return m.talkReply(r, s)
}

func (m *model) editLatest(r *board.Row) tea.Cmd {
	m.talk.since = time.Time{} // a third c: on what it's on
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

func talkWhat(r *board.Row) string {
	if r.Ticket != nil {
		return r.Ticket.ID
	}
	return detailRow(r).Label()
}

// talkFrame: a copy, as the tab's cache was built; nil follow: not to scroll
// to
func (m *model) talkFrame(content []string) (out []string, follow *stop) {
	if m.peekOn != nil {
		return m.peekFrame(content)
	}
	if !m.talkOn() {
		return content, nil
	}
	at := m.talkAt()
	if at < 0 {
		return content, nil
	}
	s := m.paneStops[at]
	out = slices.Clone(content)
	framed(out, s)
	if m.talk.follow {
		m.talk.follow = false
		return out, &s
	}
	return out, nil
}

// framed: the cursor's stop's borders in the accent, not its card's dim one;
// its sides along its lines, the rules above and under it.
func framed(lines []string, s stop) {
	for i := max(s.from-1, 0); i <= min(s.to, len(lines)-1); i++ {
		width := ui.Width(lines[i])
		l, r := s.left-1, width-s.right
		if l < 0 || r <= l {
			continue
		}
		if i < s.from || i == s.to || ui.IsRule(ansi.Cut(lines[i], l, r+1)) { // a rule in it too: its head's, say
			lines[i] = ui.AccentCols(lines[i], l, r+1)
			continue
		}
		lines[i] = ui.AccentCols(ui.AccentCols(lines[i], l, l+1), r, r+1)
	}
}

// talkScroll: the scroll centering s, its top kept in sight if taller than
// room. fromEnd: counted from the end. top: lines above it covered, the file
// head pinned.
func talkScroll(s stop, n, room, top int, fromEnd bool) int {
	height := s.to - s.from + 2
	start := s.from - 1 - max((room-height)/2, top)
	if fromEnd {
		return n - (start + room)
	}
	return start
}

// confirmDrop: a draft deleted once confirmed, shown at once (its thread
// goes with it, if its first), back if GitHub won't.
func (m *model) confirmDrop(r *board.Row, id string) tea.Cmd {
	d := m.details[detailKey(r)]
	if d == nil {
		return nil
	}
	var before []pullrequest.Thread
	m.confirm = &confirm{about: syncKey(r), title: headed("delete draft on ", rowRef(r)), said: saidOf(d, id), yes: "Confirm",
		onYes: func() tea.Cmd {
			return m.talkChange(r, func(d *detail) { before, d.Threads = d.Threads, dropDraft(d.Threads, id) },
				func(d *detail) { d.Threads = before }, "github_edit_draft", id, "") // no body: deleted
		}}
	return nil
}

// pickMine: a posted comment of mine is deleted for good, so it asks first.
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

// saidOf: the comment id on d, as a confirmation shows it; none: nil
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

// deleteMine: at once on its tab, back if GitHub won't.
func (m *model) deleteMine(r *board.Row, id string) tea.Cmd {
	var threads []pullrequest.Thread
	var comments []pullrequest.Comment
	return m.talkChange(r, func(d *detail) {
		threads, comments = d.Threads, d.Comments
		d.Threads = slices.DeleteFunc(dropDraft(d.Threads, id), func(t pullrequest.Thread) bool { return t.Comment == id })
		d.Comments = slices.DeleteFunc(slices.Clone(d.Comments), func(c pullrequest.Comment) bool { return c.ID == id })
	}, func(d *detail) { d.Threads, d.Comments = threads, comments }, "github_delete_comment", id)
}

// dropDraft: a copy of threads without the draft; the details' own kept to
// take it back
func dropDraft(threads []pullrequest.Thread, id string) []pullrequest.Thread {
	var out []pullrequest.Thread
	for _, t := range threads {
		if t.Comment == id && t.Draft {
			continue
		}
		if i := slices.IndexFunc(t.Comments, func(c pullrequest.Comment) bool { return c.ID == id }); i >= 0 {
			t.Comments = slices.Delete(slices.Clone(t.Comments), i, i+1)
			t.Replies = max(t.Replies-1, 0)
		}
		out = append(out, t)
	}
	return out
}
