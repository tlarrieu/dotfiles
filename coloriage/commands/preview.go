package commands

import (
	"bytes"
	"os"
	"os/exec"
	"slices"
	"sync"

	"github.com/tlarrieu/coloriage/colors"
)

// previewed: the apps a preview shows a theme in: those seen, that take it at
// once. The others get theirs once it's set.
var previewed = []string{"kitty", "nvim", "awesome", "deck"}

// preview: a theme shown, not set: the files it writes are put back as they
// were unless it's then applied
type preview struct {
	mode  string
	apps  []Mapping
	saved map[string][]byte // by file; nil: there was none

	wanting sync.Mutex
	wanted  string

	mu     sync.Mutex // one shown at a time
	shown  string
	closed bool
}

func newPreview() (*preview, error) {
	all, err := mappings()
	if err != nil {
		return nil, err
	}
	p := &preview{mode: getMode(), saved: map[string][]byte{}}
	for _, m := range all {
		if !slices.Contains(previewed, m.app) {
			continue
		}
		p.apps = append(p.apps, m)
		data, err := os.ReadFile(m.file(p.mode))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		p.saved[m.file(p.mode)] = data
	}
	return p, nil
}

// want: the theme to show next, over any not shown yet
func (p *preview) want(name string) {
	p.wanting.Lock()
	defer p.wanting.Unlock()
	p.wanted = name
}

func (p *preview) wants(name string) bool {
	p.wanting.Lock()
	defer p.wanting.Unlock()
	return p.wanted == name
}

// show: name, unless another is wanted since, or it's over
func (p *preview) show(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.shown == name || !p.wants(name) {
		return nil
	}
	theme, err := colors.LoadTheme(name)
	if err != nil {
		return err
	}
	p.shown = name
	for _, m := range p.apps {
		if err := m.apply(p.mode, theme.Of(p.mode)); err != nil {
			return err
		}
	}
	repaint()
	return nil
}

// close: no more shown; back: what was there before put back
func (p *preview) close(back bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if !back || p.shown == "" {
		return nil
	}
	var failed error
	for file, data := range p.saved {
		var err error
		if data == nil {
			err = os.Remove(file)
		} else {
			err = os.WriteFile(file, data, 0o644)
		}
		if err != nil {
			failed = err
		}
	}
	repaint()
	return failed
}

// current: the theme set, by deck's file of it, the same as rendered anew; "":
// none (its palette or the template changed since)
func (p *preview) current(all []string) string {
	for _, m := range p.apps {
		if m.app != "deck" {
			continue
		}
		for _, name := range all {
			theme, err := colors.LoadTheme(name)
			if err != nil {
				continue
			}
			if out, err := render(m.app, p.mode, theme.Of(p.mode)); err == nil && bytes.Equal(out, p.saved[m.file(p.mode)]) {
				return name
			}
		}
	}
	return ""
}

// repaint: the previewed apps told (deck watches its files), waited for
func repaint() {
	var all sync.WaitGroup
	for _, line := range repaints {
		all.Add(1)
		go func() {
			defer all.Done()
			_ = exec.Command(line[0], line[1:]...).Run()
		}()
	}
	all.Wait()
}

var repaints = [][]string{
	{"pkill", "--signal", "USR1", "kitty"},
	{"pkill", "--signal", "USR1", "nvim"},
	{"awesome-client", "require('theme').config(); require('panel').reset()"},
}
