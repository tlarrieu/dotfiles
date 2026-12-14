package main

import (
	"bytes"
	"context"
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

// Fenced code (a comment's, a suggestion's), colored as neovim colors it:
// its colorscheme, its treesitter parsers (see code.lua). Its language:
// the fence's, else the file the thread is on's. A frame shows it as is
// (see mdBlocks) and asks for its colors (see codeColored), deck asking
// neovim off the frame, all those wanted at once (see fetchCode), the
// frames after showing them; neovim failing (not there, too slow), no
// colors (NO_COLOR, not a terminal): as is. A diff's lines (a thread's
// code, a suggestion) on neovim's backgrounds for them too (see diffBlock)

//go:embed code.lua
var codeLua []byte

type codeKey struct{ lang, text string }

var codes struct {
	on     bool                 // neovim asked (not in tests)
	lines  map[codeKey][]string // colored, by block
	wanted map[codeKey]bool     // to ask neovim for
	asked  map[codeKey]bool     // asked (under way, or failed: not again)
	// added, removed: a diff's lines' backgrounds, neovim's (its
	// diffAdded, diffRemoved), none until it answers
	added, removed lipgloss.Style
	// wake: tells deck colors are wanted (see pics.wake)
	wake func()
}

// codeWantedMsg: code asked to be colored by a frame (see codes.wake)
type codeWantedMsg struct{}

// codeMsg: neovim's colors for the blocks asked (lines nil: it failed),
// its diffs' backgrounds
type codeMsg struct {
	keys           []codeKey
	lines          [][]string
	added, removed string
}

// startCode: code colored by neovim, from now on
func startCode() {
	codes.on = true
	codes.lines, codes.wanted, codes.asked = map[codeKey][]string{}, map[codeKey]bool{}, map[codeKey]bool{}
}

// forgetCode: the colors of the old palette forgotten (neovim's light or
// dark one follows it), each block asked again
func forgetCode() {
	if codes.on {
		clear(codes.lines)
		clear(codes.asked)
		codes.added, codes.removed = lipgloss.NewStyle(), lipgloss.NewStyle()
	}
}

// codeColored: text's lines, colored as lang (a fence's language, a file's
// name); nil not yet (asked for, see fetchCode), nor ever (no lang, neovim
// failing)
func codeColored(lang, text string) []string {
	if !codes.on || lang == "" || strings.TrimSpace(text) == "" || lipgloss.ColorProfile() == termenv.Ascii {
		return nil
	}
	key := codeKey{lang, text}
	if lines, ok := codes.lines[key]; ok {
		return lines
	}
	if !codes.asked[key] && !codes.wanted[key] {
		if len(codes.wanted) == 0 && codes.wake != nil {
			go codes.wake() // (off the frame: its program waits on it)
		}
		codes.wanted[key] = true
	}
	return nil
}

// fetchCode: neovim asked for the blocks wanted, all at once
func fetchCode() tea.Cmd {
	if !codes.on || len(codes.wanted) == 0 {
		return nil
	}
	var keys []codeKey
	for k := range codes.wanted {
		keys = append(keys, k)
		codes.asked[k] = true
	}
	clear(codes.wanted)
	return func() tea.Msg {
		out, err := colorCode(keys)
		if err != nil { // (its blocks as is: the diffs' backgrounds asked alone, still)
			backs, _ := colorCode(nil)
			out.Added, out.Removed = backs.Added, backs.Removed
		}
		return codeMsg{keys, out.Blocks, out.Added, out.Removed}
	}
}

// gotCode: neovim's colors kept, the renders made without them forgotten
func gotCode(msg codeMsg) {
	if !codes.on {
		return
	}
	if msg.added != "" || msg.removed != "" { // (told, even when its blocks failed)
		codes.added, codes.removed = backOf(msg.added), backOf(msg.removed)
		clear(mdCache)
	}
	if len(msg.lines) != len(msg.keys) {
		return
	}
	for i, k := range msg.keys {
		if want := strings.Count(k.text, "\n") + 1; len(msg.lines[i]) == want { // (else: as is)
			codes.lines[k] = msg.lines[i]
		}
	}
	clear(mdCache)
}

// colored: neovim's answer (see code.lua)
type colored struct {
	Blocks         [][]string // each block's lines
	Added, Removed string     // "#rrggbb", "" none
}

// backOf: a background of color c, none for ""
func backOf(c string) lipgloss.Style {
	if c == "" {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Background(lipgloss.Color(c))
}

// colorCode: the blocks, colored by a headless neovim (see code.lua)
func colorCode(keys []codeKey) (colored, error) {
	script := filepath.Join(os.TempDir(), "deck-code.lua")
	if old, err := os.ReadFile(script); err != nil || !bytes.Equal(old, codeLua) {
		tmp := script + "." + itoa(os.Getpid())
		if err := os.WriteFile(tmp, codeLua, 0o600); err != nil {
			return colored{}, err
		}
		if err := os.Rename(tmp, script); err != nil {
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
