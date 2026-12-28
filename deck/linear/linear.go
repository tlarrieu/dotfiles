// Package linear: Linear through the MCP portal. Each call is a JavaScript
// function the portal runs (portal_codemode_execute), calling Linear's MCP
// tools (codemode.linear_mcp_server_<tool>).
package linear

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"deck/clean"
	"deck/files"
	"deck/jq"
	"deck/mcp"
	"deck/settings"
	"deck/source"
)

// JS: code (an async arrow function) run in the portal, with p() at hand to
// read a Linear tool's answer; what it returns, as JSON (a string: as it
// is). The portal cuts an answer off past 24000 characters: a long one comes
// packed (gzip, base64), a third of its size or so.
func JS(ctx context.Context, code string) (string, error) {
	code = "async () => { const p = x => Array.isArray(x) ? JSON.parse(x[0].text) : (typeof x === 'string' ? JSON.parse(x) : x); return await (" +
		packJS + ")(await (" + code + ")()); }"
	out, err := call(ctx, "portal_codemode_execute", map[string]string{"code": code})
	if err != nil {
		return out, err
	}
	return unpack(out)
}

const (
	packed = "deck-gzip:"
	cutOff = "\n--- TRUNCATED ---\n" // the portal's, then a line of advice
)

const packJS = `async out => {
    const text = typeof out === 'string' ? out : JSON.stringify(out);
    if (!text || text.length < 20000) return text;
    const zipped = await new Response(new Blob([text]).stream().pipeThrough(new CompressionStream('gzip'))).arrayBuffer();
    let bytes = '';
    for (const b of new Uint8Array(zipped)) bytes += String.fromCharCode(b);
    return '` + packed + `' + btoa(bytes);
  }`

func unpack(out string) (string, error) {
	if i := strings.LastIndex(out, cutOff); i >= 0 && len(out)-i < 300 {
		return "", errors.New("too long an answer, cut off by the portal")
	}
	zipped, ok := strings.CutPrefix(out, packed)
	if !ok {
		return out, nil
	}
	r, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(zipped)))
	if err != nil {
		return "", fmt.Errorf("its packed answer: %w", err)
	}
	text, err := io.ReadAll(r)
	if err != nil {
		return "", fmt.Errorf("its packed answer: %w", err)
	}
	return string(text), nil
}

// call: a tool of the portal called (tests: their own)
var call = mcp.Call

// mineJS: whether a comment is mine, by its author's id, else name; me is
// get_user's answer for me; null: none.
const mineJS = `
  const mineOf = me => c => {
    const author = (c.author && c.author.id) || c.authorId;
    if (!me) return false;
    if (author) return !!me.id && author === me.id;
    return !!c.author && !!c.author.name && c.author.name === me.name;
  };`

// usersFile: Linear's usernames (displayName) by user id.
func usersFile() string { return filepath.Join(source.StateHome(), "linear", "users.json") }

func ackedFile() string { return filepath.Join(source.StateHome(), "linear", "issues", "acknowledged") }

// Issue: its comments: the latest 20, oldest first
func Issue(ctx context.Context, id string) (string, error) {
	known := "{}"
	if b, err := os.ReadFile(usersFile()); err == nil {
		var m map[string]any
		if json.Unmarshal(b, &m) == nil && m != nil {
			known = jq.Lit(m)
		}
	}
	out, err := JS(ctx, `async () => {
    const id = `+jq.Lit(id)+`, known = `+known+`;
    const [issue, comments, me] = await Promise.all([
      codemode.linear_mcp_server_get_issue({id, includeRelations: true}).then(p),
      codemode.linear_mcp_server_list_comments({issueId: id, limit: 20, orderBy: 'createdAt'}).then(p),
      codemode.linear_mcp_server_get_user({query: 'me'}).then(p).catch(() => null)]);
    // Mine (see mineJS): deck lands on what waits on me
    `+mineJS+`
    const mine = mineOf(me);
    // Their authors' usernames (a comment tells their id and name alone):
    // to mention them, of the ticket's team or not (see deck's mentionsFor).
    // Those known (see usersFile) not asked again; those asked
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
	var found map[string]any
	if json.Unmarshal(all["found"], &found) == nil && len(found) > 0 {
		_ = files.Locked(usersFile()+".lock", func() error {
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
			return files.Write(usersFile(), []byte(jq.Lit(users)+"\n"), 0o644)
		})
	}
	delete(all, "found")
	return jq.Lit(all), nil
}

// Save: fields: a JSON object
func Save(ctx context.Context, id, fields string) (string, error) {
	var f map[string]json.RawMessage
	var compact bytes.Buffer
	if err := json.Unmarshal([]byte(fields), &f); err != nil || f == nil || json.Compact(&compact, []byte(fields)) != nil {
		return "", errors.New("not a JSON object: " + fields)
	}
	return JS(ctx, `async () => {
    const saved = p(await codemode.linear_mcp_server_save_issue({...`+compact.String()+`, id: `+jq.Lit(id)+`}));
    return saved.identifier || saved.id || true;
  }`)
}

// Describe: Save, refused when id's description is no longer was: someone's
// edit would be lost
func Describe(ctx context.Context, id, fields, was string) (string, error) {
	now, err := JS(ctx, `async () => {
    const issue = p(await codemode.linear_mcp_server_get_issue({id: `+jq.Lit(id)+`}));
    return issue.description || '';
  }`)
	if err != nil {
		return "", err
	}
	if unsigned(now) != unsigned(was) {
		return "", errors.New("its description changed since")
	}
	return Save(ctx, id, fields)
}

// signed: an uploaded file's link, signed anew each time it's told
var signed = regexp.MustCompile(`(https://uploads\.linear\.app/[^\s?)"]*)\?[^\s)"]*`)

func unsigned(description string) string {
	return strings.TrimSpace(signed.ReplaceAllString(clean.String(description), "$1"))
}

// Comment: parent: its thread's first comment's id
func Comment(ctx context.Context, id, body, parent string) (string, error) {
	return JS(ctx, `async () => {
    const args = {issueId: `+jq.Lit(id)+`, body: `+jq.Lit(body)+`};
    const parent = `+jq.Lit(parent)+`;
    if (parent) args.parentId = parent;
    const saved = p(await codemode.linear_mcp_server_save_comment(args));
    return saved.id || true;
  }`)
}

func EditComment(ctx context.Context, id, body string) (string, error) {
	return JS(ctx, `async () => {
    const saved = p(await codemode.linear_mcp_server_save_comment({id: `+jq.Lit(id)+`, body: `+jq.Lit(body)+`}));
    return saved.id || true;
  }`)
}

// Labels: the team's own and the workspace's, a line each, groups left out
func Labels(ctx context.Context, team string) (string, error) {
	return JS(ctx, `async () => {
    const team = `+jq.Lit(team)+`, out = [];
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
	return JS(ctx, `async () => {
    const team = `+jq.Lit(team)+`, agentNames = `+jq.Lit(agents)+`;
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

// States: a line each: id, name, type, tab separated
func States(ctx context.Context, team string) (string, error) {
	return JS(ctx, `async () => {
    const team = `+jq.Lit(team)+`;
    const types = ['triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled', 'duplicate'];
    const started = n => /validat|verif|\bQA\b/i.test(n) ? 3 : /review/i.test(n) ? 2 : /hold/i.test(n) ? 1 : 0;
    const r = p(await codemode.linear_mcp_server_list_issue_statuses({team}));
    return (r.statuses || r).slice()
      .sort((a, b) => types.indexOf(a.type) - types.indexOf(b.type) || started(a.name) - started(b.name))
      .map(s => [s.id, s.name, s.type].join('\t')).join('\n'); // (a string: printed as it is)
  }`)
}

// Acknowledge: up to comment; the latest 200 kept
func Acknowledge(id, comment string) error {
	if id == "" || comment == "" {
		return errors.New("usage: linear_acknowledge <id> <comment id>")
	}
	file := ackedFile()
	return files.Locked(file+".lock", func() error {
		data, _ := os.ReadFile(file)
		lines := strings.SplitAfter(string(data), "\n")
		if n := len(lines); n > 0 && lines[n-1] == "" {
			lines = lines[:n-1]
		}
		if len(lines) > 199 {
			lines = lines[len(lines)-199:]
		}
		if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
			lines[n-1] += "\n" // a last line unended
		}
		return files.Write(file, []byte(strings.Join(lines, "")+id+"\t"+comment+"\n"), 0o644)
	})
}
