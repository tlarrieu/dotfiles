package main

import (
	"bytes"
	"context"
	"deck/files"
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

type codeKey struct{ lang, text string }

var codes struct {
	on     bool                 // neovim asked (not in tests)
	lines  map[codeKey][]string // colored, by block
	wanted map[codeKey]bool
	asked  map[codeKey]bool // asked (under way, or failed: not again)
	busy   bool             // neovim at work: the next ones wait, asked together
	// used: the round each colored one was last drawn in (a round: an answer)
	used  map[codeKey]int
	round int
	// added, removed: a diff's lines' backgrounds, neovim's, none until it
	// answers
	added, removed lipgloss.Style
	wake           func()
}

// codesMax: past it, those not drawn lately are forgotten. Never those on
// screen: each answer has them drawn anew, and they'd be asked for ever
const codesMax = 1024

type codeWantedMsg struct{}

// codeMsg: neovim's colors for the blocks asked (lines nil: it failed),
// its diffs' backgrounds
type codeMsg struct {
	keys           []codeKey
	lines          [][]string
	added, removed string
}

func startCode() {
	codes.on = true
	codes.lines, codes.wanted, codes.asked = map[codeKey][]string{}, map[codeKey]bool{}, map[codeKey]bool{}
	codes.used, codes.round, codes.busy = map[codeKey]int{}, 0, false
}

// forgetCode: the old palette's colors forgotten (neovim's light or dark
// one follows it).
func forgetCode() {
	if codes.on {
		clear(codes.lines)
		clear(codes.asked)
		clear(codes.used)
		codes.added, codes.removed = lipgloss.NewStyle(), lipgloss.NewStyle()
	}
}

// codeColored: text's lines, colored as lang; nil while not yet asked for,
// or never (no lang, neovim failing)
func codeColored(lang, text string) []string {
	if !codes.on || lang == "" || strings.TrimSpace(text) == "" || lipgloss.ColorProfile() == termenv.Ascii {
		return nil
	}
	key := codeKey{lang, text}
	if lines, ok := codes.lines[key]; ok {
		codes.used[key] = codes.round
		return lines
	}
	if !codes.asked[key] && !codes.wanted[key] {
		if len(codes.wanted) == 0 && codes.wake != nil {
			go codes.wake() // off the frame: its program waits on it
		}
		codes.wanted[key] = true
	}
	return nil
}

// fetchCode: one neovim at a time
func fetchCode() tea.Cmd {
	if !codes.on || codes.busy || len(codes.wanted) == 0 {
		return nil
	}
	var keys []codeKey
	for k := range codes.wanted {
		keys = append(keys, k)
		codes.asked[k] = true
	}
	clear(codes.wanted)
	codes.busy = true
	return func() tea.Msg {
		out, err := colorCode(keys)
		if err != nil { // its blocks as is: the diffs' backgrounds asked alone, still
			backs, _ := colorCode(nil)
			out.Added, out.Removed = backs.Added, backs.Removed
		}
		return codeMsg{keys, out.Blocks, out.Added, out.Removed}
	}
}

// gotCode: neovim's colors kept; the renders made without them forgotten
func gotCode(msg codeMsg) {
	codes.busy = false
	if !codes.on {
		return
	}
	if msg.added != "" || msg.removed != "" { // told, even when its blocks failed
		codes.added, codes.removed = backOf(msg.added), backOf(msg.removed)
		clear(mdCache)
	}
	if len(msg.lines) != len(msg.keys) {
		return
	}
	for i, k := range msg.keys {
		if want := strings.Count(k.text, "\n") + 1; len(msg.lines[i]) == want { // else: as is
			codes.lines[k], codes.used[k] = msg.lines[i], codes.round
			delete(codes.asked, k)
		}
	}
	clear(mdCache)
	forgetOldCode()
	codes.round++
}

func forgetOldCode() {
	if len(codes.lines) <= codesMax {
		return
	}
	for k := range codes.lines {
		if codes.used[k] < codes.round-1 {
			delete(codes.lines, k)
			delete(codes.used, k)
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
	return bg(c)
}

func colorCode(keys []codeKey) (colored, error) {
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
		in[i] = block{k.text, k.lang}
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
