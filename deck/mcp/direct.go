package mcp

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os/exec"
	"strings"
	"sync"
)

// Linear's own MCP server, without a portal: it serves the same tools, but
// runs no code. The portal's codemode is then here: the code run by node, each
// tool it calls called on Linear.

const (
	codemode = "portal_codemode_execute"
	prefix   = "linear_mcp_server_" // the portal's, before Linear's tools
)

//go:embed direct.mjs
var runner string

// directHost: Linear's (tests: their own)
var directHost = "mcp.linear.app"

func direct(u string) bool {
	at, err := url.Parse(u)
	return err == nil && at.Host == directHost
}

// execute: what code (an async function) returns, as the portal tells it
func execute(ctx context.Context, u, code string) (string, error) {
	if _, err := access(ctx, u); err != nil { // (before node is started for nothing)
		return "", err
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return "", unconfigured("node needed to reach Linear without a portal")
	}
	ctx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", runner)
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var complaint strings.Builder
	cmd.Stderr = &complaint
	if err := cmd.Start(); err != nil {
		return "", failed("node: %v", err)
	}

	var calls sync.WaitGroup
	var mu sync.Mutex // in's, signedOut's
	var signedOut error
	tell := func(v any) {
		b, _ := json.Marshal(v)
		mu.Lock()
		defer mu.Unlock()
		_, _ = in.Write(append(b, '\n'))
	}
	defer func() {
		stop()
		calls.Wait()
		in.Close()
		_ = cmd.Wait()
	}()

	tell(map[string]string{"code": code})
	for lines := bufio.NewReader(out); ; {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			if ctx.Err() != nil {
				return "", failed("Linear took too long: %v", ctx.Err())
			}
			if errors.Is(err, io.EOF) {
				_ = cmd.Wait() // (all it complained of)
				return "", failed("node: %s", cut(strings.TrimSpace(complaint.String()), 200))
			}
			return "", err
		}
		var said struct {
			ID        int
			Tool      string
			Args      json.RawMessage
			OK, Error *string
		}
		if err := json.Unmarshal(line, &said); err != nil {
			return "", failed("node: %v", err)
		}
		switch {
		case said.OK != nil:
			return *said.OK, nil
		case said.Error != nil:
			mu.Lock()
			defer mu.Unlock()
			if signedOut != nil { // told as such, whatever the code made of it
				return "", signedOut
			}
			return "", failed("%s", *said.Error)
		}
		calls.Add(1)
		go func() {
			defer calls.Done()
			a, err := callTool(ctx, u, strings.TrimPrefix(said.Tool, prefix), said.Args)
			if err != nil {
				if errors.Is(err, ErrUnconfigured) {
					mu.Lock()
					signedOut = err
					mu.Unlock()
				}
				tell(map[string]any{"id": said.ID, "error": strings.TrimPrefix(err.Error(), "mcp-portal: ")})
				return
			}
			// As JSON: its text is for a model to read, no JSON
			content := any(a.structured)
			if len(a.structured) == 0 {
				content = strings.Join(a.texts, "\n")
			}
			tell(map[string]any{"id": said.ID, "content": content})
		}()
	}
}
