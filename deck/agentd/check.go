package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"deck/check"
	"deck/work"
)

// A check (deck/check): its questions asked side by side, a one-off process
// of a harness each, in the worktree the code is in. No agents of deck's: no
// row, no state file, no notification. What comes of it: its report's file.

const (
	checkMost  = 8 * time.Minute
	checksMost = 2 // at once
)

// checkLook: how often the code is looked at: another by then, its check is
// for nothing
var checkLook = 10 * time.Second

var errStopped = errors.New("stopped")

type checking struct {
	file   string
	cancel context.CancelCauseFunc
	over   chan struct{}
}

type checks struct {
	mu   sync.Mutex
	of   map[string]*checking // by worktree
	shut bool
	free chan struct{}
}

func newChecks() *checks {
	return &checks{of: map[string]*checking{}, free: make(chan struct{}, checksMost)}
}

// check: started, or the one there already for that code; its report's file.
// again: anew
func (c *checks) check(q Request, h string) (string, error) {
	ad, err := adapterOf(h)
	if err != nil {
		return "", err
	}
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	j, err := check.Of(ctx, q.Dir, q.Value, q.Prompt)
	if err != nil {
		return "", err
	}
	env := environment(orOurs(q.Env))
	line, err := ad.check("", "", nil)
	if err != nil {
		return "", err
	}
	program, err := find(line[0], env)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	was := c.of[j.Dir]
	c.mu.Unlock()
	again := q.What == "again"
	if was != nil {
		if was.file == j.File() && !again {
			return was.file, nil
		}
		was.stop(errors.New("another check started"))
	}
	if r, err := check.Read(j.File()); err == nil && r.Whole() && !again {
		return j.File(), nil
	}
	check.Prune()
	r := j.Report()
	if err := r.Write(); err != nil {
		return "", err
	}
	run, cancel := context.WithCancelCause(context.Background())
	k := &checking{file: j.File(), cancel: cancel, over: make(chan struct{})}
	c.mu.Lock()
	if other := c.of[j.Dir]; c.shut || other != nil && other != was { // asked twice at once
		c.mu.Unlock()
		cancel(nil)
		if other == nil || other == was {
			return "", errors.New("the daemon is stopping")
		}
		return other.file, nil
	}
	c.of[j.Dir] = k
	c.mu.Unlock()
	go func() {
		c.run(run, ad, program, env, j, r)
		cancel(nil)
		c.mu.Lock()
		if c.of[j.Dir] == k {
			delete(c.of, j.Dir)
		}
		c.mu.Unlock()
		close(k.over)
	}()
	return k.file, nil
}

func (k *checking) stop(why error) {
	k.cancel(why)
	<-k.over
}

// stop: dir's, a worktree or a directory of it; false: none
func (c *checks) stop(dir string, why error) bool {
	var k *checking
	if real, err := filepath.EvalSymlinks(dir); err == nil { // as git tells a worktree
		dir = real
	}
	c.mu.Lock()
	for top, of := range c.of {
		if dir == top || strings.HasPrefix(dir, top+"/") {
			k = of
		}
	}
	c.mu.Unlock()
	if k == nil {
		return false
	}
	k.stop(why)
	return true
}

func (c *checks) close() {
	c.mu.Lock()
	c.shut = true
	var all []*checking
	for _, k := range c.of {
		all = append(all, k)
	}
	c.mu.Unlock()
	for _, k := range all {
		k.stop(errors.New("deck's daemon restarted"))
	}
}

func (c *checks) run(ctx context.Context, ad adapter, program string, env []string, j check.Job, r *check.Report) {
	var mu sync.Mutex
	tell := func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		f()
		_ = r.Write()
	}
	end := func() {
		tell(func() {
			if why := context.Cause(ctx); why != nil {
				r.Cut = why.Error()
			}
			r.Ended = time.Now()
		})
	}
	select {
	case c.free <- struct{}{}:
		defer func() { <-c.free }()
	case <-ctx.Done():
		end()
		return
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	late := time.AfterFunc(checkMost, func() { cancel(fmt.Errorf("not over in %d minutes", int(checkMost.Minutes()))) })
	defer late.Stop()
	look := func() {
		if tree, err := work.Tree(ctx, j.Dir); ctx.Err() == nil && (err != nil || tree != j.Tree) {
			cancel(errors.New(check.CutChanged))
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(checkLook):
			}
			look()
		}
	}()
	var all sync.WaitGroup
	for i := range r.Parts {
		all.Add(1)
		go func() {
			defer all.Done()
			p := &r.Parts[i]
			tell(func() { p.State = check.Running })
			start := time.Now()
			rules, prompt := j.Texts(p.Question)
			var a check.Answer
			tokens, cost, err := ask(ctx, ad, program, env, j.Dir, rules, prompt, check.Schema, j.Allow, &a)
			tell(func() {
				p.Took, p.Tokens, p.Cost = time.Since(start), tokens, cost
				if p.State = check.Done; err != nil {
					p.State, p.Why = check.Failed, err.Error()
				}
				p.Answer = a
			})
		}()
	}
	all.Wait()
	if rules, prompt := r.SameTexts(); rules != "" && ctx.Err() == nil {
		var a struct{ Same [][]int }
		_, cost, err := ask(ctx, ad, program, env, j.Dir, rules, prompt, check.SameSchema, nil, &a)
		tell(func() {
			if r.SameCost = cost; err == nil { // else each told, twice maybe
				r.Same = a.Same
			}
		})
	}
	look()
	end()
}

// ask: a question asked, its answer in a, its process and those it started ended with ctx
func ask(ctx context.Context, ad adapter, program string, env []string, dir, rules, prompt, schema string, allow []string, a any) (tokens int, cost float64, err error) {
	line, err := ad.check(rules, schema, allow)
	if err != nil {
		return 0, 0, err
	}
	cmd := exec.CommandContext(ctx, program, line[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin = strings.NewReader(prompt) // a command line takes 128k an argument
	var out strings.Builder
	errs := &tail{}
	cmd.Stdout, cmd.Stderr = &out, errs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	ran := cmd.Run()
	if why := context.Cause(ctx); why != nil {
		return 0, 0, why
	}
	answer, tokens, cost, err := ad.checked([]byte(out.String()))
	if err != nil { // what it says of it, else what its process does
		if ran != nil && out.Len() == 0 {
			err = errors.New(strings.TrimSpace(ran.Error() + ": " + errs.last()))
		}
		return tokens, cost, err
	}
	if err := json.Unmarshal(answer, a); err != nil {
		return tokens, cost, fmt.Errorf("not an answer: %w", err)
	}
	return tokens, cost, nil
}
