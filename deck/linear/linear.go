// Package linear: Linear through the MCP portal, for deck: the helpers of
// scripts/lib/linear.sh it calls (their names in each comment), printing
// what they print. Each call a JavaScript function the portal runs
// (portal_codemode_execute), calling Linear's MCP tools
// (codemode.linear_mcp_server_<tool>): the same JavaScript as there
package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"deck/mcp"
	"deck/settings"
	"deck/source"
)

// js: code (an async arrow function) run in the portal, with p() at hand
// to read a Linear tool's answer (its text content, JSON); what it returns,
// as JSON (a string: as it is): linear_js
func js(ctx context.Context, code string) (string, error) {
	code = "async () => { const p = x => Array.isArray(x) ? JSON.parse(x[0].text) : (typeof x === 'string' ? JSON.parse(x) : x); return await (" +
		code + ")(); }"
	return call(ctx, "portal_codemode_execute", map[string]string{"code": code})
}

// JS: js, for the trackers
func JS(ctx context.Context, code string) (string, error) { return js(ctx, code) }

// call: a tool of the portal called (tests: their own)
var call = mcp.Call

// lit: v as a JavaScript literal (JSON, as jq -cn --arg made it)
func lit(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// mineJS: mineOf(me)(comment): whether a comment is mine, me being
// get_user's answer for me: by its author's id, else name; who I am not
// known (null): none (linear_mine_js)
const mineJS = `
  const mineOf = me => c => {
    const author = (c.author && c.author.id) || c.authorId;
    if (!me) return false;
    if (author) return !!me.id && author === me.id;
    return !!c.author && !!c.author.name && c.author.name === me.name;
  };`

// usersFile: Linear's usernames (displayName) by user id, as Issue found
// them (linear_users_file)
func usersFile() string { return filepath.Join(source.StateHome(), "linear", "users.json") }

// ackedFile: the talk on done tickets acknowledged (linear_acked_file)
func ackedFile() string { return filepath.Join(source.StateHome(), "linear", "issues", "acknowledged") }

// locked: f run under path's lock (as flock 9 on it)
func locked(path string, f func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return f()
}

// replace: path written over with data, aside first
func replace(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Issue: a ticket, as deck's Ticket tab reads it: its description in
// full, its relations, its pull requests, its comments (the latest 20,
// oldest first, their authors' usernames), JSON: linear_issue
func Issue(ctx context.Context, id string) (string, error) {
	known := "{}"
	if b, err := os.ReadFile(usersFile()); err == nil {
		var m map[string]any
		if json.Unmarshal(b, &m) == nil && m != nil {
			known = lit(m)
		}
	}
	out, err := js(ctx, `async () => {
    const id = `+lit(id)+`, known = `+known+`;
    const [issue, comments, me] = await Promise.all([
      codemode.linear_mcp_server_get_issue({id, includeRelations: true}).then(p),
      codemode.linear_mcp_server_list_comments({issueId: id, limit: 20, orderBy: 'createdAt'}).then(p),
      codemode.linear_mcp_server_get_user({query: 'me'}).then(p).catch(() => null)]);
    // Mine (see linear_mine_js): deck lands on what waits on me
    `+mineJS+`
    const mine = mineOf(me);
    // Their authors' usernames (a comment tells their id and name alone):
    // to mention them, of the ticket's team or not (see deck's mentionsFor).
    // Those known (see linear_users_file) not asked again; those asked
    // told back (found), to keep
    const list = (comments.comments || comments).slice().reverse();
    const ids = [...new Set(list.map(c => c.author && c.author.id).filter(Boolean))].filter(id => !(id in known));
    const found = Object.fromEntries((await Promise.all(ids.map(id =>
      codemode.linear_mcp_server_get_user({query: id}).then(p).catch(() => null))))
      .filter(u => u && u.displayName).map(u => [u.id, u.displayName]));
    const names = {...known, ...found};
    return {issue, found, comments: list.map(c => ({...c, mine: mine(c),
      author: c.author && {...c.author, displayName: names[c.author.id] || null}}))};
  }`)
	if err != nil {
		return out, err
	}
	var all map[string]json.RawMessage
	if json.Unmarshal([]byte(out), &all) != nil || all == nil {
		return out, nil
	}
	// The usernames found kept (under its lock: tickets fetched at once)
	var found map[string]any
	if json.Unmarshal(all["found"], &found) == nil && len(found) > 0 {
		_ = locked(usersFile()+".lock", func() error {
			users := map[string]any{}
			if b, err := os.ReadFile(usersFile()); err == nil {
				_ = json.Unmarshal(b, &users)
			}
			if users == nil {
				users = map[string]any{}
			}
			for k, v := range found {
				users[k] = v
			}
			return replace(usersFile(), []byte(lit(users)+"\n"))
		})
	}
	delete(all, "found")
	return lit(all), nil
}

// Save: a ticket changed: fields (a JSON object) as save_issue takes them;
// its identifier once saved: linear_save
func Save(ctx context.Context, id, fields string) (string, error) {
	var f map[string]json.RawMessage
	var compact bytes.Buffer // (as given: its fields in their order)
	if err := json.Unmarshal([]byte(fields), &f); err != nil || f == nil || json.Compact(&compact, []byte(fields)) != nil {
		return "", errors.New("not a JSON object: " + fields)
	}
	return js(ctx, `async () => {
    const saved = p(await codemode.linear_mcp_server_save_issue({...`+compact.String()+`, id: `+lit(id)+`}));
    return saved.identifier || saved.id || true;
  }`)
}

// Comment: a comment on a ticket (body: markdown), as a reply in the
// thread of parent (its first comment's id) when given; its id once saved:
// linear_comment
func Comment(ctx context.Context, id, body, parent string) (string, error) {
	return js(ctx, `async () => {
    const args = {issueId: `+lit(id)+`, body: `+lit(body)+`};
    const parent = `+lit(parent)+`;
    if (parent) args.parentId = parent;
    const saved = p(await codemode.linear_mcp_server_save_comment(args));
    return saved.id || true;
  }`)
}

// EditComment: a comment of mine on a ticket written anew; its id once
// saved: linear_edit_comment
func EditComment(ctx context.Context, id, body string) (string, error) {
	return js(ctx, `async () => {
    const saved = p(await codemode.linear_mcp_server_save_comment({id: `+lit(id)+`, body: `+lit(body)+`}));
    return saved.id || true;
  }`)
}

// Labels: the labels a team's tickets can take (its own, the workspace's),
// their names, one a line, groups left out: linear_labels
func Labels(ctx context.Context, team string) (string, error) {
	return js(ctx, `async () => {
    const team = `+lit(team)+`, out = [];
    for (let cursor, n = 0; n < 10; n++) {
      const r = p(await codemode.linear_mcp_server_list_issue_labels({team, limit: 100, ...(cursor ? {cursor} : {})}));
      out.push(...(r.labels || []).filter(l => !l.isGroup && !l.archivedAt).map(l => l.name));
      if (!r.hasNextPage) break;
      cursor = r.cursor;
    }
    return [...new Set(out)].sort((a, b) => a.localeCompare(b)).join('\n'); // (a string: printed as it is)
  }`)
}

// Members: a team's members (the active ones, guests left out), me among
// them always, then the agents to delegate to (linear.agents), one a line:
// their id, their name, yes when it's me (agent: an agent; else -), their
// username (else -), tab separated: linear_members
func Members(ctx context.Context, team string) (string, error) {
	agents := settings.Load().Linear.Agents
	if agents == nil {
		agents = []string{}
	}
	return js(ctx, `async () => {
    const team = `+lit(team)+`, agentNames = `+lit(agents)+`;
    // Every page of them (Linear tells 50 at a time), me asked meanwhile
    const users = async () => {
      const out = [];
      for (let cursor, n = 0; n < 20; n++) {
        const r = p(await codemode.linear_mcp_server_list_users({team, limit: 250, ...(cursor ? {cursor} : {})}));
        out.push(...(r.users || r));
        if (!r.hasNextPage) break;
        cursor = r.cursor;
      }
      return out;
    };
    // An agent: the app user (its email Linear's apps', @oauthapp.linear.app)
    // by that name, any case (none such: left out)
    const agent = async name => {
      const r = p(await codemode.linear_mcp_server_list_users({query: name, limit: 50}));
      return (r.users || r).find(u => u.name.toLowerCase() === name.toLowerCase() && (u.email || '').endsWith('@oauthapp.linear.app'));
    };
    const [me, all, agents] = await Promise.all([codemode.linear_mcp_server_get_user({query: 'me'}).then(p), users(),
      Promise.all(agentNames.map(agent))]);
    // Me always, of the team or not (a support team's ticket, say)
    if (!all.some(u => u.id === me.id)) all.unshift(me);
    const line = (u, whose) => [u.id, u.name, whose, u.displayName || '-'].join('\t');
    return [...all.filter(u => u.isActive !== false && !u.isGuest).map(u => line(u, u.id === me.id ? 'yes' : '-')),
      ...agents.filter(u => u && u.isActive !== false && !all.some(m => m.id === u.id)).map(u => line(u, 'agent'))]
      .join('\n'); // (a string: printed as it is)
  }`)
}

// States: a team's statuses, one a line: their id, name, type, tab
// separated, in Linear's order: by type, then (started ones) in progress,
// on hold, in review, then validation, verification, QA: linear_states
func States(ctx context.Context, team string) (string, error) {
	return js(ctx, `async () => {
    const team = `+lit(team)+`;
    const types = ['triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled', 'duplicate'];
    const started = n => /validat|verif|\bQA\b/i.test(n) ? 3 : /review/i.test(n) ? 2 : /hold/i.test(n) ? 1 : 0;
    const r = p(await codemode.linear_mcp_server_list_issue_statuses({team}));
    return (r.statuses || r).slice()
      .sort((a, b) => types.indexOf(a.type) - types.indexOf(b.type) || started(a.name) - started(b.name))
      .map(s => [s.id, s.name, s.type].join('\t')).join('\n'); // (a string: printed as it is)
  }`)
}

// Acknowledge: a done ticket's talk acknowledged, up to its comment given
// (the latest 200 kept): linear_acknowledge
func Acknowledge(id, comment string) error {
	if id == "" || comment == "" {
		return errors.New("usage: linear_acknowledge <id> <comment id>")
	}
	file := ackedFile()
	return locked(file+".lock", func() error {
		data, _ := os.ReadFile(file)
		lines := strings.SplitAfter(string(data), "\n")
		if n := len(lines); n > 0 && lines[n-1] == "" {
			lines = lines[:n-1]
		}
		if len(lines) > 199 {
			lines = lines[len(lines)-199:]
		}
		if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
			lines[n-1] += "\n" // (a last line unended: ended, the new one on its own)
		}
		return replace(file, []byte(strings.Join(lines, "")+id+"\t"+comment+"\n"))
	})
}
