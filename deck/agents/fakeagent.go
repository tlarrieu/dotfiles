package agents

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"deck/source"
)

// FakeAgent: deck agent fake [--context <instructions>] [-- <prompt>]: the
// fake harness's agent (see fake.go, deck help fake-agent): answers each
// prompt by echoing it, telling deck agent state each step as a harness's
// hooks would. Prompts: the first on the command line, then one a line of
// in: "?…" asks something back (attention, until the next line), "!…" asks
// permission to run its tool (a sleep of $FAKE_TOOL_SECONDS, default 2:
// attention until the next line grants it, then running, nothing told,
// until it's over); /quit, or in's end, ends the session. Each answer
// takes $FAKE_AGENT_DELAY seconds (default 1)
func FakeAgent(args []string, in io.Reader, out, errs io.Writer) int {
	if len(args) > 0 && args[0] == "--stream" {
		return fakeStream(args[1:], in, out, errs)
	}
	context, prompt := "", ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--context" && i+1 < len(args):
			i++
			context = args[i]
		case args[i] == "--":
			if i+1 < len(args) {
				prompt = args[i+1]
			}
			i = len(args)
		default:
			fmt.Fprintln(errs, "fake-agent: unknown option "+args[i])
			return 2
		}
	}

	b, err := os.ReadFile("/proc/sys/kernel/random/uuid")
	if err != nil {
		fmt.Fprintln(errs, "fake-agent:", err)
		return 1
	}
	session := strings.TrimSpace(string(b))
	transcript, err := fakeTranscript(session)
	if err != nil {
		fmt.Fprintln(errs, "fake-agent:", err)
		return 1
	}
	cwd, _ := os.Getwd()

	// tell: deck agent state <state> [options] for this session (a child of
	// ours: agent state finds this process up its parents)
	tell := func(st string, extra ...string) {
		line := append([]string{"agent", "state", st, "--harness", "fake", "--session", session,
			"--transcript", transcript, "--cwd", cwd}, extra...)
		cmd := exec.Command(source.Bin(), line...)
		cmd.Stdout, cmd.Stderr = out, errs
		_ = cmd.Run()
	}
	titled := false
	record := func(kind, text string) { fakeRecord(transcript, kind, text) }
	// sleep: seconds of env's (fallback when unset), a child sleep: a tool
	// fakeTools finds
	sleep := func(env, fallback string) {
		_ = exec.Command("sleep", cmp.Or(os.Getenv(env), fallback)).Run()
	}

	// Ended (killed but by SIGKILL, too): told so
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-signals
		tell("end")
		os.Exit(1)
	}()
	defer tell("end")

	tell("idle")
	if context != "" {
		first, _, _ := strings.Cut(context, "\n")
		fmt.Fprintf(out, "(context: %s…)\n", first)
	}

	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 16<<20)
	// turn: prompt p answered
	turn := func(p string) {
		first, _, _ := strings.Cut(p, "\n")
		record("prompt", p)
		if !titled {
			r := []rune(first)
			record("title", string(r[:min(len(r), 60)]))
			titled = true
		}
		tell("running", "--turn")
		if asked, ok := strings.CutPrefix(first, "?"); ok {
			record("said", "Asked: "+asked)
			fmt.Fprintln(out, "Asking: "+asked)
			tell("attention", "--message", asked)
			return
		}
		if tool, ok := strings.CutPrefix(first, "!"); ok {
			tell("attention", "--message", "Wants to run: "+tool)
			lines.Scan() // (granted)
			sleep("FAKE_TOOL_SECONDS", "2")
		}
		sleep("FAKE_AGENT_DELAY", "1")
		record("said", "Did: "+first)
		fmt.Fprintln(out, "Did: "+first)
		tell("done", "--message", "Did: "+first)
	}

	if prompt != "" {
		turn(prompt)
	}
	for lines.Scan() {
		line := lines.Text()
		if line == "/quit" {
			break
		}
		if line != "" {
			turn(line)
		}
	}
	return 0
}

// fakeTranscript: a session's transcript, its directory made
func fakeTranscript(session string) (string, error) {
	dir := filepath.Join(source.StateHome(), "agents-fake")
	return filepath.Join(dir, session+".jsonl"), os.MkdirAll(dir, 0o755)
}

// fakeRecord: kind's text, added to transcript
func fakeRecord(transcript, kind, text string) {
	line, _ := json.Marshal(map[string]string{"kind": kind, "text": text})
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}
