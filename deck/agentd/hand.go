package agentd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"deck/agentd/wire"
	"deck/agents"
	"deck/source"
)

// The daemon's agents outlive it, two ways. Its program built anew (deck
// agentd upgrade, just build's): it runs the new one in its place (exec:
// same process, so its children stay its), their pipes and its socket
// left open, what it knows of them in a file (handed): they notice
// nothing, at work or not. Crashed, or stopped: they end with it, the next
// daemon resuming their sessions (see wire.Kept)

// handed: what one program leaves the next, file descriptors by number
type handed struct {
	Socket, Lock int
	Agents       []handedAgent
}

type handedAgent struct {
	Info    Info
	Kept    wire.Kept
	Turn    []Event
	Said    string
	Asks    []wire.Ask
	Left    []byte // (read of its stdout, not a line yet)
	Errs    []byte
	Adapter json.RawMessage
	Options wire.Options
	Notes   []string
	Pipes   [3]int // stdin, stdout, stderr
}

// handVar: the variable telling the file
const handVar = "DECK_AGENTD_HANDED"

// handOver: our program replaced by the one now at our path, our agents
// its (no return); an error: nothing changed, but past the last checks:
// we end then, to be started again
func (d *daemon) handOver(l *net.UnixListener, lock *os.File) error {
	self, err := program()
	if err != nil {
		return err
	}
	if out, err := exec.Command(self, "agentd", "ready").CombinedOutput(); err != nil {
		return fmt.Errorf("the new build doesn't run: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if !d.gate.TryLock() {
		for range 100 { // (requests under way: a stop's, 5 seconds at most)
			time.Sleep(100 * time.Millisecond)
			if d.gate.TryLock() {
				err = nil
				break
			}
			err = errors.New("busy: try again")
		}
		if err != nil {
			return err
		}
	}
	d.mu.Lock()
	if d.closing { // (its agents told to end)
		d.mu.Unlock()
		d.gate.Unlock()
		return errors.New("the daemon is stopping")
	}
	all := make([]*agent, 0, len(d.agents))
	for _, a := range d.agents {
		all = append(all, a)
	}
	d.mu.Unlock()
	for i := 0; slices.ContainsFunc(all, func(a *agent) bool { return a.pending() }); i++ {
		if i == 40 {
			d.gate.Unlock()
			return errors.New("an agent isn't reading what it's told, or runs a shell command of mine: try again")
		}
		time.Sleep(50 * time.Millisecond)
	}

	h := handed{}
	failed := func(err error) { // (they're read no more: the next daemon resumes them)
		fmt.Fprintln(os.Stderr, "deck agentd: not handed over: "+err.Error())
		os.Exit(1)
	}
	var mu sync.Mutex
	var freezing sync.WaitGroup
	for _, a := range all {
		freezing.Add(1)
		go func() {
			defer freezing.Done()
			if f, ok := a.freeze(); ok {
				mu.Lock()
				h.Agents = append(h.Agents, f)
				mu.Unlock()
			}
		}()
	}
	freezing.Wait()
	socket, err := l.File()
	if err != nil {
		failed(err)
	}
	h.Socket, h.Lock = inherited(socket), inherited(lock)
	b, _ := json.Marshal(h)
	file := filepath.Join(filepath.Dir(Socket()), "handed.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		failed(err)
	}
	time.Sleep(100 * time.Millisecond) // (the last answers written)
	err = syscall.Exec(self, []string{self, "agentd"}, append(os.Environ(), handVar+"="+file))
	for _, f := range []any{socket, lock, l, all} { // (not collected before, which would close them)
		runtime.KeepAlive(f)
	}
	failed(err)
	return nil
}

// program: ours, by the path we were run as (the new build's, once
// replaced: /proc tells the old one's)
func program() (string, error) {
	p, err := exec.LookPath(os.Args[0])
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

// inherited: f's descriptor, left open for our next program (its Fd would
// have it block)
func inherited(f *os.File) int {
	n := -1
	if c, err := f.SyscallConn(); err == nil {
		_ = c.Control(func(fd uintptr) {
			_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_SETFD, 0)
			n = int(fd)
		})
	}
	return n
}

// received: a descriptor of the program before us, ours alone from now on
func received(fd int, name string) *os.File {
	syscall.CloseOnExec(fd)
	return os.NewFile(uintptr(fd), name)
}

// freeze: it, for the next program, read no more; false: it just ended
func (a *agent) freeze() (handedAgent, bool) {
	a.handing.Store(true)
	_ = a.stdout.SetReadDeadline(time.Now())
	select {
	case <-a.quiet:
	case <-a.ended:
		return handedAgent{}, false
	}
	close(a.tells)
	<-a.told
	a.mu.Lock() // (for good)
	return handedAgent{Info: a.info, Kept: a.kept, Turn: a.turn, Said: a.said, Asks: a.asks, Left: a.left, Errs: []byte(a.errs.last()),
		Adapter: a.adapter.keep(), Options: a.options, Notes: a.notes, Pipes: [3]int{inherited(a.stdin), inherited(a.stdout), inherited(a.stderr)}}, true
}

// thaw: f, the program before us's, ours
func thaw(f handedAgent) (*agent, error) {
	ad, err := adapterOf(f.Info.Harness)
	if err != nil {
		return nil, err
	}
	ad.keeping(f.Adapter)
	proc, err := os.FindProcess(f.Kept.PID)
	if err != nil {
		return nil, err
	}
	a := &agent{adapter: ad, proc: proc, errs: &tail{b: f.Errs}, left: f.Left, info: f.Info, kept: f.Kept, turn: f.Turn, said: f.Said, asks: f.Asks,
		options: f.Options, notes: f.Notes,
		stdin: received(f.Pipes[0], "stdin"), stdout: received(f.Pipes[1], "stdout"), stderr: received(f.Pipes[2], "stderr")}
	_ = a.stdout.SetReadDeadline(time.Time{})
	a.run()
	a.mu.Lock()
	a.look() // (what the program before us may not have known to)
	if a.info.Window == 0 {
		a.measure()
	}
	if a.info.Cost == 0 {
		a.price()
	}
	a.mu.Unlock()
	go a.read()
	return a, nil
}

// takeOver: what the program before us left, if it did: its socket, its
// lock, its agents ours; false: started afresh
func (d *daemon) takeOver() (l *net.UnixListener, lock *os.File, ok bool, err error) {
	file := os.Getenv(handVar)
	if file == "" {
		return nil, nil, false, nil
	}
	_ = os.Unsetenv(handVar)
	b, err := os.ReadFile(file)
	_ = os.Remove(file)
	var h handed
	if err == nil {
		err = json.Unmarshal(b, &h)
	}
	if err != nil {
		return nil, nil, false, err
	}
	f := received(h.Socket, "socket")
	any, err := net.FileListener(f)
	f.Close()
	if err != nil {
		return nil, nil, false, err
	}
	l = any.(*net.UnixListener)
	l.SetUnlinkOnClose(true)
	for _, f := range h.Agents {
		a, err := thaw(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "agent %s: not taken over: %v\n", f.Info.ID, err)
			continue
		}
		d.add(a)
	}
	return l, received(h.Lock, "lock"), true, nil
}

// resume: the agents the last daemon had, ended with it: their sessions
// resumed, one it was at work in told so
func (d *daemon) resume() {
	var all sync.WaitGroup
	for _, k := range wire.AllKept() {
		all.Add(1)
		go func() {
			defer all.Done()
			// (what's left of it, the daemon killed: its session is one's)
			end(k.PID, k.Harness)
			if agents.Alive(k.ID) { // (resumed in a terminal meanwhile)
				wire.Forget(k.ID)
				return
			}
			if err := d.bring(k); err != nil {
				fmt.Fprintf(os.Stderr, "agent %s: not resumed: %v\n", k.ID, err)
				wire.Forget(k.ID)
				agents.Fell(k.Harness, k.Dir, "not resumed after a restart: "+err.Error())
			}
		}()
	}
	all.Wait()
}

// bring: the agent k tells, its session resumed (not written yet, nothing
// said in it: a new one, by its name)
func (d *daemon) bring(k wire.Kept) error {
	q := Request{Dir: k.Dir, Env: k.Env, Own: k.Own, Context: k.Context, Args: k.Args, Row: k.Row, Resume: k.Session}
	ad, err := adapterOf(k.Harness)
	if err != nil {
		return err
	}
	q.Args = ad.settled(k.Args, k.Model, k.Mode, k.Effort)
	if ad.resumable(k.Session, k.Dir) != nil {
		q.Resume = ""
	}
	a, err := start(k.ID, k.Harness, q, &k)
	if err != nil {
		return err
	}
	d.add(a)
	return nil
}

// end: harness h's process pid ended, if it runs: waited for, killed not
// ending in time
func end(pid int, h string) {
	runs := func() bool { return pid > 1 && agents.Runs(strconv.Itoa(pid), h) }
	if !runs() {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for late := time.Now().Add(2 * stopWait); time.Now().Before(late); time.Sleep(50 * time.Millisecond) {
		if !runs() {
			return
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(100 * time.Millisecond)
}

// adopt: the agent of session, one a terminal runs, stopped there, resumed
// here: where it was, on its options and environment
func (d *daemon) adopt(session string) (*agent, error) {
	d.mu.Lock()
	busy := d.agents[session] != nil || d.resuming[session] || d.closing
	if !busy {
		d.resuming[session] = true
	}
	d.mu.Unlock()
	if busy {
		return nil, errors.New("deck runs it already")
	}
	defer func() { d.mu.Lock(); delete(d.resuming, session); d.mu.Unlock() }()

	s := source.ReadAgent(session)
	h := s.Get("harness")
	pid, _ := strconv.Atoi(s.Get("pid"))
	if pid < 2 || !agents.Runs(s.Get("pid"), h) {
		return nil, errors.New("it's gone")
	}
	if _, err := agents.HarnessDo(h, "background", s.Get("pid")); err == nil {
		return nil, errors.New("it runs in its harness's own background")
	}
	ad, err := adapterOf(h)
	if err != nil {
		return nil, err
	}
	proc := "/proc/" + s.Get("pid")
	k := wire.Kept{ID: session, Session: session, Harness: h, State: s.Get("state"), Adopted: true}
	if _, err := agents.HarnessDo(h, "interrupted", s.Get("transcript")); err == nil && k.State != "done" { // (no hook tells)
		k.State = "idle"
	}
	k.Started, _ = strconv.ParseInt(s.Get("started"), 10, 64)
	if pr := s.Get("pr"); pr != "-" {
		k.Row = pr
	}
	// Where it started: its session's kept by directory
	cwd, _ := os.Readlink(proc + "/cwd")
	for _, dir := range []string{cwd, s.Get("root")} {
		if k.Dir == "" && filepath.IsAbs(dir) && (ad.transcript(session, dir) == "" || ad.transcript(session, dir) == s.Get("transcript")) {
			k.Dir = dir
		}
	}
	if k.Dir == "" {
		return nil, errors.New("where it was started isn't known")
	}
	env, err := os.ReadFile(proc + "/environ")
	if err != nil {
		return nil, err
	}
	k.Env = strings.Split(strings.TrimRight(string(env), "\x00"), "\x00")
	for _, e := range k.Env {
		if strings.HasPrefix(e, "DECK_ROW=") || strings.HasPrefix(e, "DECK_SETUP=") {
			k.Own = append(k.Own, e)
		}
	}
	if h == "claude" {
		line, _ := os.ReadFile(proc + "/cmdline")
		k.Args = adoptedArgs(strings.Split(strings.TrimRight(string(line), "\x00"), "\x00"))
	}
	if _, err := agents.HarnessDo(h, "busy", s.Get("pid")); err == nil {
		k.Busy = true
	}
	if err := ad.resumable(session, k.Dir); err != nil && k.State != "idle" { // (never prompted: a new one)
		return nil, err
	}

	if err := k.Keep(); err != nil { // (before it ends: its worktree not swept)
		return nil, err
	}
	end(pid, h)
	if err := d.bring(k); err != nil {
		wire.Forget(session)
		return nil, fmt.Errorf("stopped, but not resumed: %w (its session: %s, in %s)", err, session, k.Dir)
	}
	return d.agent(session)
}

// adoptedArgs: of a claude's command line, the options one of ours takes
func adoptedArgs(line []string) []string {
	var out []string
	for i := 1; i < len(line) && line[i] != "--"; i++ {
		name, value, joined := strings.Cut(line[i], "=")
		if !slices.Contains(claudePassed, name) {
			continue
		}
		if !joined && i+1 < len(line) {
			i++
			value = line[i]
		}
		if value != "" {
			out = append(out, name, value)
		}
	}
	return out
}
