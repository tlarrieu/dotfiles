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

// JS: code (an async arrow function) run in the portal, toolsJS at hand; what
// it returns, as JSON (a string: as it is). The portal cuts an answer off past
// 24000 characters: a long one comes packed (gzip, base64), a third of its
// size or so.
func JS(ctx context.Context, code string) (string, error) {
	code = "async () => {" + toolsJS + "  return await (" + packJS + ")(await (" + code + ")()); }"
	out, err := Call(ctx, "portal_codemode_execute", map[string]string{"code": code})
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

// Call: a tool of the portal called (tests: their own)
var Call = mcp.Call

// usersFile: Linear's usernames (displayName) by user id.
func usersFile() string { return filepath.Join(source.StateHome(), "linear", "users.json") }

func ackedFile() string { return filepath.Join(source.StateHome(), "linear", "issues", "acknowledged") }

// Issue: its comments: the latest 20, oldest first; its history: none if it
// can't be told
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
    const [told, talk, me, history] = await Promise.all([issue(id, {...LINKS, ...STATES, description: true, relations: true}),
      commentsOf([id]), whoami().catch(() => null), historyOf(id).catch(() => [])]);
    // Their authors' usernames (a comment tells their id and name alone):
    // to mention them, of the ticket's team or not (see deck's mentionsFor).
    // Those known (see usersFile) not asked again; those asked
    // told back (found), to keep
    const comments = (talk[told.id] || []).slice(-20);
    const ids = [...new Set(comments.filter(c => c.author.type === 'User').map(c => c.author.id))].filter(id => !(id in known));
    const users = await retrieve('User', ids, {displayName: true}).catch(() => []);
    const found = Object.fromEntries(users.filter(u => u.displayName).map(u => [u.id, u.displayName]));
    const names = {...known, ...found};
    // Mine: deck lands on what waits on me
    return {issue: {...told, states: undefined}, states: told.states, found, history, comments: comments.map(c => ({...c, mine: !!me && c.author.id === me.id,
      author: {...c.author, displayName: names[c.author.id] || null}}))};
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
    const {state, assignee, delegate, project, addLabels = [], removeLabels = [], ...fields} = `+compact.String()+`;
    const id = `+jq.Lit(id)+`, now = await issue(id);
    const ref = id => id === undefined ? undefined : id && {id};
    // By id, one's name being any team's, any group's. (issueOf tells names alone)
    const add = async name => {
      const {labels} = await ask('ListIssueLabels', {view: {type: 'Team', team: {id: now.teamId}}, name, select: every('id', 'name')});
      if (!labels.length) throw new Error('no label ' + name);
      return labels[0].id;
    };
    const has = removeLabels.length ? items((await retrieve('Issue', [now.uuid], {labels: true}))[0].labels) : [];
    const ids = {add: await Promise.all(addLabels.map(add)),
      remove: has.filter(l => removeLabels.includes(own(l.name))).map(l => l.id)};
    const labels = Object.entries(ids).filter(([, ids]) => ids.length).map(([type, ids]) => ({type, ids}));
    const args = {issue: {id: now.uuid}, ...fields, state: ref(state), delegate: ref(delegate), project: ref(project),
      assignee: ref(assignee === 'me' ? (await whoami()).id : assignee), labels: labels.length ? labels : undefined};
    await ask('UpdateIssue', Object.fromEntries(Object.entries(args).filter(([, v]) => v !== undefined)));
    return now.id;
  }`)
}

// Describe: Save, refused when id's description is no longer was: someone's
// edit would be lost
func Describe(ctx context.Context, id, fields, was string) (string, error) {
	now, err := JS(ctx, `async () => {
    return (await issue(`+jq.Lit(id)+`, {description: true})).description || '';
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
    const parent = `+jq.Lit(parent)+`;
    const target = parent ? {type: 'Comment', id: parent} : {type: 'Issue', id: (await issue(`+jq.Lit(id)+`)).uuid};
    await ask('PostComment', {target, body: `+jq.Lit(tagged(body))+`});
    return true;
  }`)
}

func EditComment(ctx context.Context, id, body string) (string, error) {
	return JS(ctx, `async () => {
    await ask('EditComment', {comment: {id: `+jq.Lit(id)+`}, body: `+jq.Lit(tagged(body))+`});
    return true;
  }`)
}

// mention: @username, code left alone (its first alternatives)
var mention = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`|(^|[\\s(\\[{\"'])@([\\pL\\d_-]+(?:\\.[\\pL\\d_-]+)*)")

// tagged: body, the @username it tells as Linear's tags: as text, they would
// mention no one. One unknown (see usersFile, the members deck lists): as is
func tagged(body string) string {
	if !strings.Contains(body, "@") {
		return body
	}
	ids := map[string]string{}
	lists, _ := filepath.Glob(filepath.Join(source.StateHome(), "linear", "members", "*"))
	for _, list := range lists {
		b, _ := os.ReadFile(list)
		for l := range strings.Lines(string(b)) {
			if f := strings.Split(strings.TrimSpace(l), "\t"); len(f) > 3 && f[3] != "-" { // id, name, whose, username
				ids[f[3]] = f[0]
			}
		}
	}
	known := map[string]string{}
	if b, err := os.ReadFile(usersFile()); err == nil {
		_ = json.Unmarshal(b, &known)
	}
	for id, name := range known {
		ids[name] = id
	}
	return mention.ReplaceAllStringFunc(body, func(m string) string {
		if f := mention.FindStringSubmatch(m); ids[f[2]] != "" {
			return f[1] + `<user id="` + ids[f[2]] + `" notify />`
		}
		return m
	})
}

// Labels: the team's own and the workspace's, a line each, groups left out
func Labels(ctx context.Context, name string) (string, error) {
	return JS(ctx, `async () => {
    const view = {type: 'Team', team: {id: (await team(`+jq.Lit(name)+`)).id}}, out = [];
    for (let n = 0; n < 40; n++) {
      const r = await ask('ListIssueLabels', {view, limit: 50, skip: out.length, select: {name: true}}); // (groups, archived ones left out)
      out.push(...r.labels.map(l => own(l.name)));
      if (!r.page.hasMore || !r.labels.length) break;
    }
    return [...new Set(out)].sort((a, b) => a.localeCompare(b)).join('\n'); // (a string: printed as it is)
  }`)
}

// Members: a team's members (the active ones, guests left out), me among
// them always, then the agents to delegate to (linear.agents), one a line:
// their id, their name, yes when it's me (agent: an agent; else -), their
// username (else -), tab separated: linear_members
func Members(ctx context.Context, name string) (string, error) {
	agents := settings.Load().Linear.Agents
	if agents == nil {
		agents = []string{}
	}
	return JS(ctx, `async () => {
    const agentNames = `+jq.Lit(agents)+`, select = every('id', 'name', 'displayName', 'email', 'role');
    // Every page of them (the active ones alone), me asked meanwhile
    const users = async () => {
      const {id} = await team(`+jq.Lit(name)+`), out = [];
      for (let n = 0; n < 20; n++) {
        const r = await ask('ListUsers', {team: {id}, limit: 250, skip: out.length, select});
        out.push(...r.users);
        if (!r.page.hasMore || !r.users.length) break;
      }
      return out;
    };
    // An agent: the app user (its email Linear's apps', @oauthapp.linear.app)
    // by that name, any case (none such: left out)
    const agent = async name => (await ask('ListUsers', {query: name, limit: 50, select})).users
      .find(u => u.name.toLowerCase() === name.toLowerCase() && (u.email || '').endsWith('@oauthapp.linear.app'));
    const [me, all, agents] = await Promise.all([whoami(), users(), Promise.all(agentNames.map(agent))]);
    // Me always, of the team or not (a support team's ticket, say)
    if (!all.some(u => u.id === me.id)) all.unshift(me);
    const line = (u, whose) => [u.id, u.name, whose, u.displayName || '-'].join('\t');
    return [...all.filter(u => u.role !== 'guest').map(u => line(u, u.id === me.id ? 'yes' : '-')),
      ...agents.filter(u => u && !all.some(m => m.id === u.id)).map(u => line(u, 'agent'))]
      .join('\n'); // (a string: printed as it is)
  }`)
}

// States: a line each: id, name, type, tab separated
func States(ctx context.Context, name string) (string, error) {
	return JS(ctx, `async () => {
    const types = ['triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled', 'duplicate'];
    const started = n => /validat|verif|\bQA\b/i.test(n) ? 3 : /review/i.test(n) ? 2 : /hold/i.test(n) ? 1 : 0;
    const {issueStates} = await team(`+jq.Lit(name)+`, {issueStates: {limit: 100, select: every('id', 'name', 'stateType')}});
    return items(issueStates)
      .sort((a, b) => types.indexOf(a.stateType) - types.indexOf(b.stateType) || started(a.name) - started(b.name))
      .map(s => [s.id, s.name, s.stateType].join('\t')).join('\n'); // (a string: printed as it is)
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
