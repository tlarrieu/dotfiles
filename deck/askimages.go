package main

import (
	"deck/ui"
	"fmt"
)

func (a *ask) addImage(path string) {
	a.images = append(a.images, path)
	a.input.InsertString(fmt.Sprintf("[Image #%d]", len(a.images)))
	a.fit()
}

// imagePath: the path of [Image #n]. "": none such.
func (a *ask) imagePath(ref string) string {
	m := ui.ImageRef.FindStringSubmatch(ref)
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
	return ui.ImageRef.ReplaceAllStringFunc(text, func(ref string) string {
		if p := a.imagePath(ref); p != "" {
			return "(image: " + p + ")"
		}
		return ref
	})
}

func (a *ask) pieces(text string) []piece {
	var out []piece
	at := 0
	for _, loc := range ui.ImageRef.FindAllStringIndex(text, -1) {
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

// piece: the prompt cut at its images; an image is its path.
type piece struct {
	text  string
	image bool
	typed bool // a shell command's !
}
