package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"deck/diff"
	"deck/files"
	"deck/source"
)

// The texts left unsent (talkDrafts, leftTexts, undescribed), on disk too, so
// quitting keeps them: a file each, as another deck running has its own.

type unsentText struct {
	Kind, Key, Text, Was string
	Images               []string   `json:",omitempty"`
	Box                  *unsentBox `json:",omitempty"`
}

type unsentBox struct {
	Row                 string
	Tab                 int
	Key                 string
	Edit                bool
	Code                int
	Path                string
	New, Note           bool
	End                 int
	FirstSide, LastSide string
	FirstNum, LastNum   int
}

func unsentDir() string { return filepath.Join(source.StateHome(), "deck", "unsent") }

// unsentTexts: by file name, as written
func (m *model) unsentTexts() map[string]string {
	out := map[string]string{}
	add := func(u unsentText) {
		sum := sha256.Sum256([]byte(u.Kind + "\x00" + u.Key))
		if data, err := json.Marshal(u); err == nil {
			out[hex.EncodeToString(sum[:12])+".json"] = string(data)
		}
	}
	for k, d := range m.talkDrafts {
		b := d.box
		add(unsentText{Kind: "comment", Key: k, Text: d.text, Was: b.was, Box: &unsentBox{b.row, b.tab, b.key, b.edit, b.code, b.path,
			b.new, b.note, b.end, b.first.Side, b.last.Side, b.first.Num, b.last.Num}})
	}
	for k, d := range m.leftTexts {
		if !strings.HasPrefix(k, workNoteKey) { // its note goes with deck, and another gets its number
			add(unsentText{Kind: "text", Key: k, Text: d.text, Was: d.was, Images: d.images})
		}
	}
	for k, d := range m.undescribed {
		add(unsentText{Kind: "description", Key: k, Text: d.text, Was: d.was})
	}
	return out
}

// saveUnsent: what changed since last saved. A failure: tried again on the
// next message, told by q meanwhile.
func (m *model) saveUnsent() {
	if m.unsentDir == "" || len(m.talkDrafts)+len(m.leftTexts)+len(m.undescribed)+len(m.unsentSaved) == 0 {
		return
	}
	if m.unsentSaved == nil {
		m.unsentSaved = map[string]string{}
	}
	texts := m.unsentTexts()
	for name, text := range texts {
		if m.unsentSaved[name] == text {
			continue
		}
		if os.MkdirAll(m.unsentDir, 0o700) == nil && files.Write(filepath.Join(m.unsentDir, name), []byte(text), 0o600) == nil {
			m.unsentSaved[name] = text
		}
	}
	for name := range m.unsentSaved {
		if _, ok := texts[name]; !ok {
			_ = os.Remove(filepath.Join(m.unsentDir, name))
			delete(m.unsentSaved, name)
		}
	}
}

// unsentLost: how many quitting would lose
func (m *model) unsentLost() int {
	n := len(m.talkDrafts) + len(m.leftTexts) + len(m.undescribed)
	for name, text := range m.unsentTexts() {
		if m.unsentSaved[name] == text {
			n--
		}
	}
	return n
}

func (m *model) loadUnsent(dir string) {
	m.unsentDir, m.unsentSaved = dir, map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		var u unsentText
		if err != nil || filepath.Ext(e.Name()) != ".json" || json.Unmarshal(data, &u) != nil {
			continue
		}
		switch b := u.Box; {
		case u.Kind == "comment" && b != nil:
			m.keepUnsent(talkBox{row: b.Row, tab: b.Tab, key: b.Key, edit: b.Edit, code: b.Code, path: b.Path, new: b.New, note: b.Note,
				end: b.End, was: u.Was, first: diff.Ref{Side: b.FirstSide, Num: b.FirstNum}, last: diff.Ref{Side: b.LastSide, Num: b.LastNum}}, u.Text)
		case u.Kind == "text":
			m.leave(u.Key, leftText{u.Text, u.Was, u.Images})
		case u.Kind == "description":
			m.keepUndescribed(u.Key, undescribed{u.Text, u.Was})
		default:
			continue
		}
		m.unsentSaved[e.Name()] = string(data)
	}
}
