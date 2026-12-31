// Package check: my code checked before it goes to the remote, by agents that
// didn't write it. Each has one question (prompts/), only reads, and answers
// in JSON. The daemon runs them (deck/agentd); here, what they're given and
// what comes of it.
package check

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"deck/files"
	"deck/settings"
	"deck/source"
	"deck/work"
)

//go:embed prompts/*.md
var prompts embed.FS

// Questions: a prompt each; what it asks, for me
var Questions = []struct{ Name, About string }{
	{"people", "What people see"},
	{"meaning", "What the change counts as"},
	{"failures", "What can go wrong"},
}

// Job: what to check: Tree, dir's files as they are, against Base
type Job struct {
	Dir, Base, Tree string
	Allow           []string // commands, by how they start
	purpose, added  string
	about           string // Allow's
}

// ErrNothing: no code changed but specs, docs, noise
var ErrNothing = errors.New("nothing to check")

var docs = []string{"*.md", "*.mdx", "docs/**"}

// secrets: named to the agents, their lines not given: one not tracked yet,
// nor ignored, would go to the model
var secrets = []string{".env", ".env.*", "*.pem", "*.key", "*.p12", "*.pfx", "id_rsa", "id_ed25519", ".netrc", ".npmrc",
	"**/.credentials/**", "**/.ssh/**", "credentials.json", "credentials.yml", "credentials.yaml", "secrets.yml", "secrets.yaml"}

// Of: base: the branch it merges into; "": the default one. purpose: "": the
// commits' messages
func Of(ctx context.Context, dir, base, purpose string) (Job, error) {
	c, err := work.CodeOf(ctx, dir, "", base, "")
	if err != nil {
		return Job{}, err
	}
	if !work.OnOrigin(ctx, c.Dir, cmp.Or(base, "HEAD")) { // CodeOf makes do with another
		if base == "" {
			return Job{}, errors.New("origin's default branch isn't known here (git remote set-head origin --auto), nor a base told")
		}
		return Job{}, fmt.Errorf("no branch %s of origin's here", base)
	}
	if c.Base == "" {
		return Job{}, errors.New("no commit yet")
	}
	j := Job{Dir: c.Dir, Base: c.Base, Tree: c.Tree, purpose: strings.TrimSpace(purpose)}
	all, err := work.AddedTo(ctx, c.Dir, c.Base, c.Tree)
	if err != nil {
		return j, err
	}
	set := settings.Load()
	repo := work.Repo(ctx, c.Dir)
	j.Allow, j.about = set.Checks[repo].Allow, set.Checks[repo].About
	noise, seeded := set.GitHub.Noise[repo]
	if !seeded {
		text, _ := os.ReadFile(filepath.Join(c.Dir, ".gitattributes"))
		noise = settings.Generated(string(text))
	}
	aside := settings.Matcher(append(slices.Clone(set.SpecPatterns()), noise...))
	isDoc, isSecret := settings.Matcher(docs), settings.Matcher(secrets)
	code := false
	var given []work.Added
	for _, f := range all {
		if aside != nil && aside(f.Path) {
			continue
		}
		if isSecret(f.Path) {
			f = work.Added{Path: f.Path + " (may hold secrets: don't open it)"}
		} else {
			code = code || !isDoc(f.Path)
		}
		given = append(given, f)
	}
	if !code {
		return j, ErrNothing
	}
	j.added = added(given)
	if j.purpose == "" {
		j.purpose = work.Messages(ctx, c.Dir, c.Base)
	}
	return j, nil
}

// answerIn: what an agent is told it has; it stops by itself, mostly
const answerIn = 4 * time.Minute

// addedMost: past it, where the lines are, not the lines: they'd fill its
// context
const addedMost = 200 << 10

func added(all []work.Added) string {
	write := func(whole bool) string {
		var b strings.Builder
		for _, f := range all {
			fmt.Fprintf(&b, "== %s\n", f.Path)
			if len(f.Hunks) == 0 {
				b.WriteString("(no line added)\n")
			}
			for _, h := range f.Hunks {
				if !whole {
					fmt.Fprintf(&b, "@ lines %d-%d\n", h.From, h.From+len(h.Lines)-1)
					continue
				}
				fmt.Fprintf(&b, "@ line %d\n", h.From)
				for _, l := range h.Lines {
					b.WriteString("+" + l + "\n")
				}
			}
		}
		return b.String()
	}
	if s := write(true); len(s) <= addedMost {
		return s
	}
	return write(false)
}

// Texts: a question's rules, its system prompt, and its prompt
func (j Job) Texts(question string) (context, prompt string) {
	read := func(name string) string {
		b, _ := prompts.ReadFile("prompts/" + name + ".md")
		return string(b)
	}
	context = read("common") + "\n"
	if len(j.Allow) > 0 {
		context += read("facts") + "\n- " + strings.Join(j.Allow, "\n- ") + "\n\n" + j.about + "\n\n"
	}
	context += read(question)
	now := time.Now()
	prompt = "Answer your question about the change your directory holds, some of it maybe not committed yet.\n\n" +
		"It's " + now.Format("15:04:05") + ": answer by " + now.Add(answerIn).Format("15:04:05") + ".\n\n"
	about := j.purpose
	if about == "" {
		about = "(not told: from the code)"
	}
	about = "Its purpose, as told by its author's ticket, pull request or commits:\n\n<purpose>\n" + about + "\n</purpose>\n"
	if question == "failures" { // what was there before is told to this one alone: the others would excuse a problem by it
		return context, prompt + fmt.Sprintf("The change: git diff %s %s (the second: the files as they are here, untracked ones too).\n\n", j.Base, j.Tree) + about
	}
	return context, prompt + about + "\nThe lines it adds, by file, their numbers those of the files here:\n\n<added>\n" + j.added + "</added>\n"
}

type Problem struct {
	Title    string   `json:"title"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Steps    []string `json:"steps"`
	Expected string   `json:"expected"`
	Sure     bool     `json:"sure"`
	Older    bool     `json:"older"`
	Question string   `json:"question,omitempty"` // ours to tell
	// Also: the same, as others told it
	Also []Problem `json:"also,omitempty"`
}

type Answer struct {
	Problems  []Problem `json:"problems"`
	Unchecked []string  `json:"unchecked"`
	Right     int       `json:"right"`
	Places    []Place   `json:"places,omitempty"`
}

// Place: one of those it had to answer for, that none is skipped unsaid
type Place struct {
	At     string `json:"at"`
	What   string `json:"what"`
	Answer string `json:"answer"`
	Right  bool   `json:"right"`
}

// Schema: Answer's, what a harness holds its answer to
const Schema = `{"type":"object","additionalProperties":false,"required":["problems","unchecked","right"],"properties":{` +
	`"problems":{"type":"array","items":{"type":"object","additionalProperties":false,` +
	`"required":["title","file","line","steps","expected","sure","older"],"properties":{` +
	`"title":{"type":"string"},"file":{"type":"string"},"line":{"type":"integer"},"steps":{"type":"array","items":{"type":"string"}},` +
	`"expected":{"type":"string"},"sure":{"type":"boolean"},"older":{"type":"boolean"}}}},` +
	`"unchecked":{"type":"array","items":{"type":"string"}},"right":{"type":"integer"},` +
	`"places":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["at","what","answer","right"],"properties":{` +
	`"at":{"type":"string"},"what":{"type":"string"},"answer":{"type":"string"},"right":{"type":"boolean"}}}}}}`

type State string

const (
	Waiting State = "waiting"
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed" // Why
)

// Part: a question's
type Part struct {
	Question string        `json:"question"`
	State    State         `json:"state"`
	Why      string        `json:"why,omitempty"`
	Took     time.Duration `json:"took,omitempty"`
	Tokens   int           `json:"tokens,omitempty"` // those it wrote
	Cost     float64       `json:"cost,omitempty"`   // in dollars, as its harness reckons it
	Answer
}

// Report: a file each, written again as its parts go
type Report struct {
	Dir     string    `json:"dir"`
	Base    string    `json:"base"`
	Tree    string    `json:"tree"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	// Cut: why it ended before its parts did ("": it didn't)
	Cut    string `json:"cut,omitempty"`
	Daemon int    `json:"daemon"` // its pid: gone, so is what it ran
	Parts  []Part `json:"parts"`
	// Same: problems that are one, by their numbers, all parts' in a row
	Same     [][]int `json:"same,omitempty"`
	SameCost float64 `json:"same_cost,omitempty"`
}

func (j Job) Report() *Report {
	r := &Report{Dir: j.Dir, Base: j.Base, Tree: j.Tree, Started: time.Now(), Daemon: os.Getpid()}
	for _, q := range Questions {
		r.Parts = append(r.Parts, Part{Question: q.Name, State: Waiting})
	}
	return r
}

func dir() string { return filepath.Join(source.StateHome(), "deck", "checks") }

// File: the same code on the same base: the same report
func (j Job) File() string { return filepath.Join(dir(), j.Tree+"-"+cut(j.Base, 12)+".json") }

func (r *Report) File() string { return Job{Tree: r.Tree, Base: r.Base}.File() }

func cut(s string, n int) string { return s[:min(len(s), n)] }

func (r *Report) Write() error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir(), 0o755); err != nil {
		return err
	}
	return files.Write(r.File(), append(b, '\n'), 0o644)
}

func Read(file string) (*Report, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var r Report
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Ended.IsZero() && syscall.Kill(r.Daemon, 0) != nil {
		r.Cut, r.Ended = "what ran it is gone", r.Started
	}
	return &r, nil
}

// CutChanged: the code isn't that anymore
const CutChanged = "the code changed meanwhile"

// Unanswered: why it isn't Whole
func (r *Report) Unanswered() string {
	why := r.Cut
	for _, p := range r.Parts {
		if why == "" && p.State == Failed {
			why = p.Why
		}
	}
	return why
}

func (r *Report) Over() bool { return !r.Ended.IsZero() }

// Whole: every question answered
func (r *Report) Whole() bool {
	return r.Over() && r.Cut == "" && !slices.ContainsFunc(r.Parts, func(p Part) bool { return p.State != Done })
}

// all: in the parts' order, what Same's numbers are of
func (r *Report) all() []Problem {
	var all []Problem
	for _, p := range r.Parts {
		for _, f := range p.Problems {
			f.Question = p.Question
			all = append(all, f)
		}
	}
	return all
}

// Problems: the sure ones first, one told by several once
func (r *Report) Problems() []Problem {
	all := r.all()
	told := make([]bool, len(all))
	first := map[int][]int{}
	for _, g := range r.Same { // a model's: maybe numbers of none, or twice
		var here []int
		for _, n := range g {
			if n >= 0 && n < len(all) && !told[n] {
				told[n] = true
				here = append(here, n)
			}
		}
		if len(here) > 0 {
			first[here[0]] = here[1:]
		}
	}
	var out []Problem
	for n, p := range all {
		also, leads := first[n]
		if told[n] && !leads {
			continue
		}
		for _, o := range also {
			p.Also = append(p.Also, all[o])
			p.Sure = p.Sure || all[o].Sure
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

func rank(p Problem) int {
	if p.Sure {
		return 0
	}
	return 1
}

// SameSchema: Same's
const SameSchema = `{"type":"object","additionalProperties":false,"required":["same"],"properties":{` +
	`"same":{"type":"array","items":{"type":"array","items":{"type":"integer"}}}}}`

// SameTexts: its rules and prompt, to tell which problems are one; "": too
// few to ask
func (r *Report) SameTexts() (context, prompt string) {
	all := r.all()
	if len(all) < 2 {
		return "", ""
	}
	b, _ := prompts.ReadFile("prompts/same.md")
	var out strings.Builder
	for n, p := range all {
		fmt.Fprintf(&out, "%d. %s\n   %s:%d\n   - %s\n   Expected: %s\n", n, p.Title, p.File, p.Line, strings.Join(p.Steps, "\n   - "), p.Expected)
	}
	return string(b), out.String()
}

// unsettled: places told not right, that no problem is about: an agent may
// leave there what it couldn't confirm
func (r *Report) unsettled() []Place {
	all := r.all()
	var out []Place
	for _, part := range r.Parts {
		for _, p := range part.Places {
			if !p.Right && !slices.ContainsFunc(all, func(f Problem) bool { return p.At == fmt.Sprintf("%s:%d", f.File, f.Line) }) {
				out = append(out, p)
			}
		}
	}
	return out
}

const kept = 30 * 24 * time.Hour

// Prune: reports too old to be about code still around removed
func Prune() {
	all, _ := filepath.Glob(filepath.Join(dir(), "*.json"))
	for _, f := range all {
		if info, err := os.Stat(f); err == nil && time.Since(info.ModTime()) > kept {
			_ = os.Remove(f)
		}
	}
}

// Text: r, to read
func (r *Report) Text() string {
	var b strings.Builder
	for i, p := range r.Problems() {
		p.text(&b, fmt.Sprintf("%d. ", i+1))
	}
	if b.Len() == 0 {
		b.WriteString("No problem found")
		if !r.Whole() {
			b.Reset()
			b.WriteString("Not checked whole: no problem found by then")
		}
		b.WriteString("\n")
	}
	if open := r.unsettled(); len(open) > 0 {
		b.WriteString("\nNot settled:\n")
		for _, p := range open {
			fmt.Fprintf(&b, "- %s, %s: %s\n", p.At, p.What, p.Answer)
		}
	}
	head := false
	for _, p := range r.Parts {
		for _, u := range p.Unchecked {
			if !head {
				head = true
				b.WriteString("\nNot checked:\n")
			}
			b.WriteString("- " + u + "\n")
		}
	}
	fmt.Fprintf(&b, "\nAgainst %s\n", cut(r.Base, 12))
	for i, p := range r.Parts {
		fmt.Fprintf(&b, "%-26s %s", Questions[i].About, p.State)
		switch p.State {
		case Done:
			fmt.Fprintf(&b, ", %d found, %d looked at, %s, %.1fk tokens, $%.2f", len(p.Problems), max(p.Right, len(p.Places)), p.Took.Round(time.Second), float64(p.Tokens)/1000, p.Cost)
		case Failed:
			b.WriteString(": " + p.Why)
		}
		b.WriteString("\n")
	}
	if r.SameCost > 0 {
		fmt.Fprintf(&b, "%-26s $%.2f\n", "Those told twice", r.SameCost)
	}
	if r.Cut != "" {
		b.WriteString("Cut short: " + r.Cut + "\n")
	}
	return b.String()
}

func (p Problem) text(b *strings.Builder, lead string) {
	var marks []string
	if !p.Sure {
		marks = append(marks, "not sure")
	}
	if p.Older {
		marks = append(marks, "older than the change")
	}
	mark := ""
	if len(marks) > 0 {
		mark = " (" + strings.Join(marks, ", ") + ")"
	}
	fmt.Fprintf(b, "%s%s%s\n   %s:%d\n", lead, p.Title, mark, p.File, p.Line)
	for _, s := range p.Steps {
		b.WriteString("   - " + s + "\n")
	}
	b.WriteString("   Expected: " + p.Expected + "\n")
	for _, a := range p.Also {
		fmt.Fprintf(b, "   Told too: %s (%s:%d)\n", a.Title, a.File, a.Line)
	}
}
