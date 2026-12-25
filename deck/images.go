package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Images in prompts, as Claude Code takes them: ctrl+v saves a clipboard
// image, marked [Image #n] in the prompt. Sent to a running agent, they go
// with its text; as a new agent's first prompt, as "(image: <path>)".

// imageTypes: clipboard image formats, the first held one wins.
var imageTypes = []struct{ mime, ext string }{
	{"image/png", "png"}, {"image/jpeg", "jpg"}, {"image/webp", "webp"}, {"image/gif", "gif"},
}

// imagesDir: where pasted images go. Kept a day at most.
func imagesDir() string { return filepath.Join(os.TempDir(), "deck-images") }

const imagesKept = 24 * time.Hour

type (
	imageMsg     struct{ path string }
	imageErrMsg  struct{ err string }
	pasteTextMsg struct{}
)

// pasteImage: saves the clipboard's image; no image: its text, pasted by the
// input itself.
func pasteImage() tea.Msg {
	targets, err := exec.Command("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o").Output()
	if err != nil {
		return pasteTextMsg{}
	}
	held := map[string]bool{}
	for _, t := range strings.Fields(string(targets)) {
		held[t] = true
	}
	for _, t := range imageTypes {
		if !held[t.mime] {
			continue
		}
		data, err := exec.Command("xclip", "-selection", "clipboard", "-t", t.mime, "-o").Output()
		if err != nil || len(data) == 0 {
			return imageErrMsg{"Could not read the clipboard's image"}
		}
		dir := imagesDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return imageErrMsg{"Could not save the image: " + err.Error()}
		}
		sweepImages(dir)
		path := filepath.Join(dir, fmt.Sprintf("%d.%s", time.Now().UnixNano(), t.ext))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return imageErrMsg{"Could not save the image: " + err.Error()}
		}
		return imageMsg{path}
	}
	return pasteTextMsg{}
}

func sweepImages(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > imagesKept {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

var imageRef = regexp.MustCompile(`\[Image #(\d+)\]`)

func (a *ask) addImage(path string) {
	a.images = append(a.images, path)
	a.input.InsertString(fmt.Sprintf("[Image #%d]", len(a.images)))
	a.fit()
}

// imagePath: the path of [Image #n]. "": none such.
func (a *ask) imagePath(ref string) string {
	m := imageRef.FindStringSubmatch(ref)
	if m == nil {
		return ""
	}
	var n int
	fmt.Sscanf(m[1], "%d", &n)
	if n < 1 || n > len(a.images) {
		return ""
	}
	return a.images[n-1]
}

// inline: the prompt with its images as "(image: <path>)", for a first
// prompt.
func (a *ask) inline(text string) string {
	return imageRef.ReplaceAllStringFunc(text, func(ref string) string {
		if p := a.imagePath(ref); p != "" {
			return "(image: " + p + ")"
		}
		return ref
	})
}

// piece: the prompt cut at its images; an image is its path.
type piece struct {
	text  string
	image bool
	typed bool // a shell command's !
}

func (a *ask) pieces(text string) []piece {
	var out []piece
	at := 0
	for _, loc := range imageRef.FindAllStringIndex(text, -1) {
		p := a.imagePath(text[loc[0]:loc[1]])
		if p == "" {
			continue
		}
		if at < loc[0] {
			out = append(out, piece{text: text[at:loc[0]]})
		}
		out = append(out, piece{text: p, image: true})
		at = loc[1]
	}
	if at < len(text) {
		out = append(out, piece{text: text[at:]})
	}
	return out
}
