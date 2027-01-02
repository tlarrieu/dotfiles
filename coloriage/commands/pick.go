package commands

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"deck/theme"
	"deck/ui"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

const promptGlyph = "\ueb5c" // cod symbol_color: a palette

// Pick: a theme picked among cards (see grid), filtered by what's typed (as
// deck's filters), shown all over as one is moved to (see preview): enter sets
// it, esc puts back the one before.

// settle: how long a theme stays picked before it's shown
const settle = 120 * time.Millisecond

type picking struct {
	cards         []card
	shown         []card // those matching the filter
	sel           int    // in shown
	filter        textinput.Model
	grid          grid
	shapes        shapes
	out           io.StringWriter // for the shapes; nil: none
	preview       *preview
	at            string // the last one picked, shown or about to be
	chosen        string
	why           string // the last one couldn't be shown
	width, height int
}

type (
	settledMsg string // picked a while ago
	shownMsg   struct{ err error }
)

func newPicking(p *preview) *picking {
	all := names()
	m := &picking{preview: p, at: p.current(all), filter: textinput.New()}
	m.filter.Prompt = ""
	m.filter.Cursor.SetMode(cursor.CursorHide)
	m.filter.Focus()
	m.cards = cards(all, m.at, p.mode)
	m.refilter()
	m.recolor()
	return m
}

func Pick() error {
	p, err := newPreview()
	if err != nil {
		return err
	}
	m := newPicking(p)
	out := &ui.CursorOutput{File: os.Stdout}
	m.out = out
	program := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithoutSignalHandler(),
		tea.WithOutput(out))
	// Its window closed too: the theme before is put back
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		for range signals {
			program.Quit()
		}
	}()
	_, err = program.Run()
	if back := p.close(m.chosen == ""); err == nil {
		err = back
	}
	if m.chosen == "" {
		return err
	}
	return applyApart(m.chosen)
}

// applyApart: in a session of its own, as what it starts would end with our
// window
func applyApart(name string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "apply", name)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// recolor: in the theme shown, as deck's
func (m *picking) recolor() {
	for _, a := range m.preview.apps {
		if a.app == "deck" {
			theme.Load(a.file(m.preview.mode)).Apply()
		}
	}
}

// refilter: the one picked kept while it matches, else the first
func (m *picking) refilter() {
	terms := ui.ParseTerms(m.filter.Value())
	m.shown = nil
	for _, c := range m.cards {
		if terms.Match(c.name) {
			m.shown = append(m.shown, c)
		}
	}
	m.sel = max(slices.IndexFunc(m.shown, func(c card) bool { return c.name == m.at }), 0)
}

func (m *picking) Init() tea.Cmd { return tea.SetWindowTitle("Themes") }

func (m *picking) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.fit()
		if m.out != nil && m.shapes.measure() {
			_, _ = m.out.WriteString(m.shapes.send(m.cards))
		}
	case tea.KeyMsg:
		return m, m.key(msg)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	case settledMsg:
		if string(msg) != m.at {
			return m, nil
		}
		return m, func() tea.Msg { return shownMsg{m.preview.show(string(msg))} }
	case shownMsg:
		m.why = ""
		if msg.err != nil {
			m.why = msg.err.Error()
		}
		m.recolor()
	}
	return m, nil
}

func (m *picking) key(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		return tea.Quit
	case "enter":
		return m.choose()
	case "left", "shift+tab", "ctrl+p":
		return m.pick(m.sel - 1)
	case "right", "tab", "ctrl+n":
		return m.pick(m.sel + 1)
	case "up":
		return m.pickRow(-1)
	case "down":
		return m.pickRow(1)
	case "home":
		return m.pick(0)
	case "end":
		return m.pick(len(m.shown) - 1)
	}
	was := m.filter.Value()
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	if m.filter.Value() == was {
		return cmd
	}
	m.refilter()
	return tea.Batch(cmd, m.pick(m.sel))
}

// mouse: a click picks a card, one more sets it
func (m *picking) mouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m.pickRow(-1)
	case tea.MouseButtonWheelDown:
		return m.pickRow(1)
	case tea.MouseButtonLeft:
		switch k := m.grid.at(msg.X, msg.Y, len(m.shown)); k {
		case -1:
		case m.sel:
			return m.choose()
		default:
			return m.pick(k)
		}
	}
	return nil
}

func (m *picking) choose() tea.Cmd {
	if len(m.shown) == 0 {
		return nil
	}
	m.chosen = m.shown[m.sel].name
	return tea.Quit
}

// pickRow: the card above or under, if there's one; from over a last row cut
// short, its last
func (m *picking) pickRow(by int) tea.Cmd {
	to := m.sel + by*m.grid.columns
	if last := len(m.shown) - 1; to > last && m.sel/m.grid.columns < last/m.grid.columns {
		to = last
	}
	if to < 0 || to >= len(m.shown) {
		return nil
	}
	return m.pick(to)
}

// pick: the k-th shown, seen all over once settled on
func (m *picking) pick(k int) tea.Cmd {
	m.sel = max(min(k, len(m.shown)-1), 0)
	m.fit()
	if len(m.shown) == 0 || m.shown[m.sel].name == m.at {
		return nil
	}
	m.at = m.shown[m.sel].name
	m.preview.want(m.at)
	name := m.at
	return tea.Tick(settle, func(time.Time) tea.Msg { return settledMsg(name) })
}

func (m *picking) fit() { m.grid.fit(m.width, m.height, len(m.shown), len(m.cards), m.sel) }

func (m *picking) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	lines := make([]string, m.height)
	middle := func(s string) string { return strings.Repeat(" ", max((m.width-ui.Width(s))/2, 0)) + s }
	drawn := m.grid.draw(m.shown, m.sel, m.shapes.on())
	if len(m.shown) == 0 {
		drawn = []string{middle(theme.Dim.Render("No such theme"))}
	}
	copy(lines[min(m.grid.top, m.height):], drawn)
	if m.shapes.on() {
		lines[0] = m.shapes.place(&m.grid, m.shown, m.sel) + lines[0]
	}
	switch typed := m.filter.Value(); {
	case m.why != "":
		lines[m.grid.filter] = middle(theme.Red.Render(ui.Cut(m.why, m.width)))
	case typed != "": // nothing but the cards till then
		lines[m.grid.filter] = middle(theme.Accent.Render(promptGlyph+"  ") + ui.TypedIn(typed, m.filter.Position(), m.width-6))
	}
	return ui.PlaceCursor(strings.Join(lines, "\n"))
}
