// Package agentd: deck agentd, the daemon running deck's agents: each a
// process of its harness without a terminal, a child of the daemon's, so
// that deck comes and goes and they carry on. deck, and the terminal
// (deck agentd spawn), reach it on a socket (Socket), JSON lines both ways
// (see wire). Each harness is spoken to by its adapter (adapter.go).
//
// Its agents' states are told as any other's (agents.Tell: the same state
// files, no window in them): the panel, agent-list, the notifications see
// them as they do the others. Run by systemd (deck-agentd.service).
package agentd

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	"deck/agentd/wire"
	"deck/agents"
)

type daemon struct {
	mu       sync.Mutex
	agents   map[string]*agent
	closing  bool
	resuming map[string]bool // (sessions being resumed)
	starts   sync.WaitGroup  // (agents being started: waited for, closing)
	gate     sync.RWMutex    // (held by each request; by the hand-over, for good)
	hand     func() error    // (see handOver)
}

// listen: the daemon's socket, ours alone (another daemon at work: an
// error), the lock saying so
func listen() (*net.UnixListener, *os.File, error) {
	path := Socket()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, err
	}
	// A lock, not the socket, tells whether one runs: a killed one's stays
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, err
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, nil, errors.New("one runs already")
	}
	_ = os.Remove(path)
	old := syscall.Umask(0o177) // (mine only)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	syscall.Umask(old)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	return l, lock, nil
}

// serve: l's connections, until it's closed
func (d *daemon) serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go d.converse(c)
	}
}

// close: every agent stopped, waited for: the next daemon resumes them
func (d *daemon) close() {
	d.mu.Lock()
	d.closing = true
	d.mu.Unlock()
	d.starts.Wait()
	d.mu.Lock()
	var all sync.WaitGroup
	for _, a := range d.agents {
		all.Add(1)
		go func() { defer all.Done(); a.leave() }()
	}
	d.mu.Unlock()
	all.Wait()
}

// conn: a client's connection, what it's sent queued: a slow one holds no
// agent; one too far behind is dropped (it connects again, a snapshot
// catching it up)
type conn struct {
	c    net.Conn
	out  chan Reply
	done chan struct{}
}

func (c *conn) send(r Reply) {
	select {
	case c.out <- r:
	default:
		c.c.Close()
	}
}

func (d *daemon) converse(nc net.Conn) {
	c := &conn{c: nc, out: make(chan Reply, 4096), done: make(chan struct{})}
	written := make(chan struct{})
	go func() {
		defer close(written)
		defer nc.Close()
		w := json.NewEncoder(nc)
		for {
			select {
			case r := <-c.out:
				if w.Encode(r) != nil {
					return
				}
			case <-c.done:
				return
			}
		}
	}()
	watched := map[*agent]bool{}
	defer func() {
		for a := range watched {
			a.unwatch(c)
		}
		close(c.done)
		<-written
	}()
	r := bufio.NewReaderSize(nc, 1<<16)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var q Request
		if err := json.Unmarshal(line, &q); err != nil {
			c.send(Reply{Error: "not a request: " + err.Error()})
			continue
		}
		if q.Do == "upgrade" {
			if err := d.hand(); err != nil { // (nil: never, our program replaced)
				c.send(Reply{Re: q.ID, Error: err.Error()})
			}
			continue
		}
		if !d.gate.TryRLock() {
			c.send(Reply{Re: q.ID, Error: wire.Restarting})
			continue
		}
		if q.Do == "watch" {
			a, err := d.agent(q.Agent)
			if err != nil {
				c.send(Reply{Re: q.ID, Error: err.Error()})
				d.gate.RUnlock()
				continue
			}
			watched[a] = true
			a.watch(c, q.ID, q.Term)
			d.gate.RUnlock()
			continue
		}
		if q.Do == "options" {
			a, err := d.agent(q.Agent)
			r := Reply{Re: q.ID, OK: true}
			if err != nil {
				r = Reply{Re: q.ID, Error: err.Error()}
			} else {
				r.Agents, r.Options = []Info{a.now()}, a.can()
			}
			d.gate.RUnlock()
			c.send(r)
			continue
		}
		if q.Do == "mcp" || q.Do == "cost" {
			var answer func() (Event, error)
			a, err := d.agent(q.Agent)
			switch {
			case err != nil:
			case q.Do == "cost":
				answer, err = a.cost()
			default:
				answer, err = a.mcp(q.What, q.Value)
			}
			d.gate.RUnlock() // (told it: its answer awaited without holding a hand-over)
			r := Reply{Re: q.ID, OK: true}
			if err == nil {
				var e Event
				e, err = answer()
				r.Servers, r.URL, r.Spent = e.Servers, e.URL, e.Spent
			}
			if err != nil {
				r = Reply{Re: q.ID, Error: err.Error()}
			}
			c.send(r)
			continue
		}
		infos, err := d.do(q)
		d.gate.RUnlock()
		if err != nil {
			c.send(Reply{Re: q.ID, Error: err.Error()})
			continue
		}
		c.send(Reply{Re: q.ID, OK: true, Agents: infos})
	}
}

// do: a request's, but watch
func (d *daemon) do(q Request) ([]Info, error) {
	switch q.Do {
	case "list":
		d.mu.Lock()
		defer d.mu.Unlock()
		infos := []Info{}
		for _, a := range d.agents {
			infos = append(infos, a.now())
		}
		sort.Slice(infos, func(i, j int) bool {
			a, b := infos[i], infos[j]
			return a.Started < b.Started || a.Started == b.Started && a.ID < b.ID
		})
		return infos, nil
	case "spawn":
		a, err := d.spawn(q)
		if err != nil {
			return nil, err
		}
		return []Info{a.now()}, nil
	}
	if q.Do == "adopt" || q.Do == "restart" {
		again := d.adopt
		if q.Do == "restart" {
			again = d.restart
		}
		a, err := again(q.Agent)
		if err != nil {
			return nil, err
		}
		return []Info{a.now()}, nil
	}
	a, err := d.agent(q.Agent)
	if err != nil {
		return nil, err
	}
	switch q.Do {
	case "prompt":
		err = a.prompt(q.Prompt, q.Images)
	case "interrupt":
		err = a.interrupt()
	case "answer":
		err = a.answer(q.Asked, q.Decision)
	case "set":
		err = a.set(q.What, q.Value)
	case "shell":
		err = a.shell(q.Prompt)
	case "seen":
		a.seen()
	case "stop":
		a.stop()
	default:
		err = fmt.Errorf("no such request: %q", q.Do)
	}
	return nil, err
}

func (d *daemon) agent(id string) (*agent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if a := d.agents[id]; a != nil {
		return a, nil
	}
	return nil, fmt.Errorf("no such agent: %q", id)
}

func (d *daemon) spawn(q Request) (*agent, error) {
	d.mu.Lock()
	if d.closing {
		d.mu.Unlock()
		return nil, errors.New("the daemon is stopping")
	}
	d.starts.Add(1)
	d.mu.Unlock()
	defer d.starts.Done()

	if !filepath.IsAbs(q.Dir) {
		return nil, fmt.Errorf("not a full path: %q", q.Dir)
	}
	b, err := os.ReadFile("/proc/sys/kernel/random/uuid")
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(string(b))
	if q.Resume != "" {
		id = q.Resume
		if agents.Alive(id) { // (two at one session: its transcript torn between them)
			return nil, fmt.Errorf("session %s is running already", id)
		}
		d.mu.Lock()
		taken := d.agents[id] != nil || d.resuming[id]
		if !taken {
			d.resuming[id] = true
		}
		d.mu.Unlock()
		if taken {
			return nil, fmt.Errorf("session %s is running already", id)
		}
		defer func() { d.mu.Lock(); delete(d.resuming, id); d.mu.Unlock() }()
	}
	a, err := start(id, cmp.Or(q.Harness, agents.Harness()), q, nil)
	if err != nil {
		return nil, err
	}
	d.add(a)
	return a, nil
}

// add: a, one of ours till it ends
func (d *daemon) add(a *agent) {
	id := a.now().ID
	d.mu.Lock()
	d.agents[id] = a
	d.mu.Unlock()
	go func() {
		<-a.ended
		d.mu.Lock()
		if d.agents[id] == a {
			delete(d.agents, id)
		}
		d.mu.Unlock()
	}()
}
