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
)

// Fenced code (a comment's, a suggestion's), colored as neovim colors it:
// its colorscheme, its treesitter parsers (see code.lua). Its language:
// the fence's, else the file the thread is on's. A frame shows it as is
// (see mdBlocks) and asks for its colors (see codeColored), deck asking
// neovim off the frame, all those wanted at once (see fetchCode), the
// frames after showing them; neovim failing (not there, too slow): as is

//go:embed code.lua
var codeLua []byte

type codeKey struct{ lang, text string }

var codes struct {
	on     bool                 // neovim asked (not in tests)
	lines  map[codeKey][]string // colored, by block
	wanted map[codeKey]bool     // to ask neovim for
	asked  map[codeKey]bool     // asked (under way, or failed: not again)
	// wake: tells deck colors are wanted (see pics.wake)
	wake func()
}

// codeWantedMsg: code asked to be colored by a frame (see codes.wake)
type codeWantedMsg struct{}

// codeMsg: neovim's colors for the blocks asked (lines nil: it failed)
type codeMsg struct {
	keys  []codeKey
	lines [][]string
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
	}
}

// codeColored: text's lines, colored as lang (a fence's language, a file's
// name); nil not yet (asked for, see fetchCode), nor ever (no lang, neovim
// failing)
func codeColored(lang, text string) []string {
	if !codes.on || lang == "" || strings.TrimSpace(text) == "" {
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
		lines, _ := colorCode(keys)
		return codeMsg{keys, lines}
	}
}

// gotCode: neovim's colors kept, the renders made without them forgotten
func gotCode(msg codeMsg) {
	if !codes.on || len(msg.lines) != len(msg.keys) {
		return
	}
	for i, k := range msg.keys {
		if want := strings.Count(k.text, "\n") + 1; len(msg.lines[i]) == want { // (else: as is)
			codes.lines[k] = msg.lines[i]
		}
	}
	clear(mdCache)
}

// colorCode: the blocks, colored by a headless neovim (see code.lua), each
// block's lines
func colorCode(keys []codeKey) ([][]string, error) {
	script := filepath.Join(os.TempDir(), "deck-code.lua")
	if old, err := os.ReadFile(script); err != nil || !bytes.Equal(old, codeLua) {
		tmp := script + "." + itoa(os.Getpid())
		if err := os.WriteFile(tmp, codeLua, 0o600); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, script); err != nil {
			return nil, err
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
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "nvim", "--headless", "-u", "NONE", "-i", "NONE", "-n", "-l", script)
	c.Stdin = bytes.NewReader(data)
	out, err := c.Output()
	if err != nil {
		return nil, err
	}
	var lines [][]string
	return lines, json.Unmarshal(out, &lines)
}
