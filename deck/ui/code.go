package ui

import (
	"bytes"
	"context"
	"deck/files"
	"deck/theme"

	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Fenced code, colored as neovim colors it (its colorscheme, its treesitter
// parsers). A frame shows it as is and asks for its colors; neovim is asked
// off the frame, all those wanted at once. Neovim failing (not there, too
// slow), or NO_COLOR, not a terminal: as is. A diff's lines (a thread's
// code, a suggestion) on neovim's backgrounds for them too

//go:embed code.lua
var codeLua []byte

type CodeKey struct{ Lang, Text string }

var Codes struct {
	On     bool                 // neovim asked (not in tests)
	lines  map[CodeKey][]string // colored, by block
	Wanted map[CodeKey]bool
	asked  map[CodeKey]bool // asked (under way, or failed: not again)
	busy   bool             // neovim at work: the next ones wait, asked together
	// used: the round each colored one was last drawn in (a round: an answer)
	used  map[CodeKey]int
	round int
	// Added, Removed: a diff's lines' backgrounds, neovim's, none until it
	// answers
	Added, Removed lipgloss.Style
	Wake           func()
}

// codesMax: past it, those not drawn lately are forgotten. Never those on
// screen: each answer has them drawn anew, and they'd be asked for ever
const codesMax = 1024

type CodeWantedMsg struct{}

// CodeMsg: neovim's colors for the blocks asked (lines nil: it failed),
// its diffs' backgrounds
type CodeMsg struct {
	Keys           []CodeKey
	Lines          [][]string
	added, removed string
}

func StartCode() {
	Codes.On = true
	Codes.lines, Codes.Wanted, Codes.asked = map[CodeKey][]string{}, map[CodeKey]bool{}, map[CodeKey]bool{}
	Codes.used, Codes.round, Codes.busy = map[CodeKey]int{}, 0, false
}

// ForgetCode: the old palette's colors forgotten (neovim's light or dark
// one follows it).
func ForgetCode() {
	if Codes.On {
		clear(Codes.lines)
		clear(Codes.asked)
		clear(Codes.used)
		Codes.Added, Codes.Removed = lipgloss.NewStyle(), lipgloss.NewStyle()
	}
}

// CodeColored: text's lines, colored as lang; nil while not yet asked for,
// or never (no lang, neovim failing)
func CodeColored(lang, text string) []string {
	if !Codes.On || lang == "" || strings.TrimSpace(text) == "" || lipgloss.ColorProfile() == termenv.Ascii {
		return nil
	}
	key := CodeKey{lang, text}
	if lines, ok := Codes.lines[key]; ok {
		Codes.used[key] = Codes.round
		return lines
	}
	if !Codes.asked[key] && !Codes.Wanted[key] {
		if len(Codes.Wanted) == 0 && Codes.Wake != nil {
			go Codes.Wake() // off the frame: its program waits on it
		}
		Codes.Wanted[key] = true
	}
	return nil
}

// FetchCode: one neovim at a time
func FetchCode() tea.Cmd {
	if !Codes.On || Codes.busy || len(Codes.Wanted) == 0 {
		return nil
	}
	var keys []CodeKey
	for k := range Codes.Wanted {
		keys = append(keys, k)
		Codes.asked[k] = true
	}
	clear(Codes.Wanted)
	Codes.busy = true
	return func() tea.Msg {
		out, err := colorCode(keys)
		if err != nil { // its blocks as is: the diffs' backgrounds asked alone, still
			backs, _ := colorCode(nil)
			out.Added, out.Removed = backs.Added, backs.Removed
		}
		return CodeMsg{keys, out.Blocks, out.Added, out.Removed}
	}
}

// GotCode: neovim's colors kept; the renders made without them forgotten
func GotCode(msg CodeMsg) {
	Codes.busy = false
	if !Codes.On {
		return
	}
	if msg.added != "" || msg.removed != "" { // told, even when its blocks failed
		Codes.Added, Codes.Removed = backOf(msg.added), backOf(msg.removed)
		clear(MdCache)
	}
	if len(msg.Lines) != len(msg.Keys) {
		return
	}
	for i, k := range msg.Keys {
		if want := strings.Count(k.Text, "\n") + 1; len(msg.Lines[i]) == want { // else: as is
			Codes.lines[k], Codes.used[k] = msg.Lines[i], Codes.round
			delete(Codes.asked, k)
		}
	}
	clear(MdCache)
	forgetOldCode()
	Codes.round++
}

func forgetOldCode() {
	if len(Codes.lines) <= codesMax {
		return
	}
	for k := range Codes.lines {
		if Codes.used[k] < Codes.round-1 {
			delete(Codes.lines, k)
			delete(Codes.used, k)
		}
	}
}

type colored struct {
	Blocks         [][]string
	Added, Removed string // "#rrggbb", "" none
}

// backOf: a background of color c, none for ""
func backOf(c string) lipgloss.Style {
	if c == "" {
		return lipgloss.NewStyle()
	}
	return theme.Bg(c)
}

func colorCode(keys []CodeKey) (colored, error) {
	script := filepath.Join(os.TempDir(), "deck-code.lua")
	if old, err := os.ReadFile(script); err != nil || !bytes.Equal(old, codeLua) {
		if err := files.Write(script, codeLua, 0o600); err != nil {
			return colored{}, err
		}
	}
	type block struct {
		Code string `json:"code"`
		Lang string `json:"lang"`
	}
	in := make([]block, len(keys))
	for i, k := range keys {
		in[i] = block{k.Text, k.Lang}
	}
	data, err := json.Marshal(in)
	if err != nil {
		return colored{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "nvim", "--headless", "-u", "NONE", "-i", "NONE", "-n", "-l", script)
	c.Stdin = bytes.NewReader(data)
	out, err := c.Output()
	if err != nil {
		return colored{}, err
	}
	var got colored
	return got, json.Unmarshal(out, &got)
}
