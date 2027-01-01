package ui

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

// ImagesDir: where pasted images go.
func ImagesDir() string { return filepath.Join(os.TempDir(), "deck-images") }

const imagesKept = 24 * time.Hour

type (
	ImageMsg     struct{ Path string }
	ImageErrMsg  struct{ Err string }
	PasteTextMsg struct{}
)

// PasteImage: saves the clipboard's image; no image: its text, pasted by the
// input itself.
func PasteImage() tea.Msg {
	targets, err := exec.Command("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o").Output()
	if err != nil {
		return PasteTextMsg{}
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
			return ImageErrMsg{"Could not read the clipboard's image"}
		}
		dir := ImagesDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return ImageErrMsg{"Could not save the image: " + err.Error()}
		}
		sweepImages(dir)
		path := filepath.Join(dir, fmt.Sprintf("%d.%s", time.Now().UnixNano(), t.ext))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return ImageErrMsg{"Could not save the image: " + err.Error()}
		}
		return ImageMsg{path}
	}
	return PasteTextMsg{}
}

func sweepImages(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > imagesKept {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

var ImageRef = regexp.MustCompile(`\[Image #(\d+)\]`)
