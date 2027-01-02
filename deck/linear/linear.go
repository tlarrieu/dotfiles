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
	"slices"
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
	out, err := JS(ctx, `async () => {
    const id = `+jq.Lit(id)+`, known = `+usersKnown()+`, heard = `+jq.Lit(heard(id))+`;
    const [told, talk, me, history] = await Promise.all([issue(id, {...LINKS, ...STATES, ...RELATIONS, description: true}),
      commentsOf([id]), whoami().catch(() => null), historyOf(id).catch(() => [])]);
    return {issue: {...told, states: undefined}, states: told.states, history: history.map(e => ({...e, mine: !!me && e.byId === me.id})),
      ...await authored((talk[told.id] || []).slice(-20), me, known, heard)};
  }`)
	return usersKept(out, err)
}

// Project: its page, its updates and comments (an update's id: update:<id>,
// the parent of its comments), the oldest first; its history: none if it
// can't be told
func Project(ctx context.Context, id string) (string, error) {
	return usersKept(JS(ctx, `async () => {
    const id = `+jq.Lit(id)+`, known = `+usersKnown()+`;
    const word = every('id', 'createdAt', 'url', 'author', 'health', 'body');
    const [[p], me, r] = await Promise.all([retrieve('Project', [id], {...every('name', 'url', 'description', 'content', 'status', 'statusType', 'priority', 'health',
        'progressRatio', 'startDate', 'targetDate', 'lead', 'createdAt', 'creator', 'initiatives', 'labels', 'members'), teams: {limit: 50, select: {name: true}},
        milestones: {limit: 50, select: every('id', 'name', 'status', 'progressRatio', 'targetDate', 'url')}, documents: {limit: 50, select: every('title', 'url')},
        links: {limit: 50, select: every('title', 'url')}, comments: talkAsked(true, 100), updates: {limit: 50, select: {...word, comments: talkAsked(true, 100)}}}),
      whoami().catch(() => null), ask('QueryProjectActivity', {projects: [{id}], include: ['history'], limit: 100}).catch(() => null)]);
    if (!p) throw new Error('no project ' + id);
    const names = l => items(l).map(x => own(x.name)), of = x => x || {}, stones = items(p.milestones);
    // Its history tells a milestone, a team by its id alone
    const named = Object.fromEntries([...stones, ...items(p.teams)].map(s => [s.id, s.name.replace(/"/g, '&quot;')]));
    for (const e of r ? (r.results ? r.results[0] : r).timeline : [])
      e.description = (e.description || '').replace(/<(project-milestone|team) id="([^"]*)"[^>]*>/g, (_, kind, id) => '<' + kind + ' id="' + id + '" label="' + (named[id] || 'one gone since') + '" />');
    const updates = items(p.updates).flatMap(u => {
      const id = 'update:' + u.id;
      return [{...flat({...u, id}, null), url: u.url, health: u.health, update: true}, ...talkOf(u.comments).map(c => ({...c, parentId: id, url: u.url}))];
    });
    return {project: {name: p.name, url: p.url, description: p.description, content: p.content, status: of(p.status).name, statusType: p.statusType,
        priority: ['Urgent', 'High', 'Medium', 'Low'].indexOf(p.priority) + 1, health: p.health, progress: percent(p.progressRatio), startDate: p.startDate, targetDate: p.targetDate,
        lead: of(p.lead).name, leadMine: !!me && of(p.lead).id === me.id, createdAt: p.createdAt, createdBy: of(p.creator).name,
        initiatives: names(p.initiatives), labels: names(p.labels), members: names(p.members), teams: names(p.teams),
        milestones: stones.map(s => ({name: s.name, status: s.status, progress: percent(s.progressRatio), targetDate: s.targetDate, url: s.url})),
        documents: items(p.documents).map(d => ({title: d.title, url: d.url})), links: items(p.links).map(l => ({title: l.title, url: l.url}))},
      history: r ? eventsOf(r) : [], ...await authored(byDate([...updates, ...talkOf(p.comments).map(c => ({...c, url: p.url}))]), me, known)};
  }`))
}

// usersKnown: usersFile's, as JSON
func usersKnown() string {
	var m map[string]any
	if b, err := os.ReadFile(usersFile()); err == nil && json.Unmarshal(b, &m) == nil && m != nil {
		return jq.Lit(m)
	}
	return "{}"
}

// usersKept: an answer less the usernames it found, those kept in usersFile
func usersKept(out string, err error) (string, error) {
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

// Save: fields: a JSON object. dueDate: 2027-01-08, null for none
func Save(ctx context.Context, id, fields string) (string, error) {
	var f map[string]json.RawMessage
	var compact bytes.Buffer
	if err := json.Unmarshal([]byte(fields), &f); err != nil || f == nil || json.Compact(&compact, []byte(fields)) != nil {
		return "", errors.New("not a JSON object: " + fields)
	}
	return JS(ctx, `async () => {
    const {state, assignee, delegate, project, dueDate, addLabels = [], removeLabels = [], ...fields} = `+compact.String()+`;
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
    const args = {issue: {id: now.uuid}, ...fields, state: ref(state), delegate: ref(delegate), project: ref(project), dueDate: dueDate && {date: dueDate},
      assignee: ref(assignee === 'me' ? (await whoami()).id : assignee), labels: labels.length ? labels : undefined};
    await ask('UpdateIssue', Object.fromEntries(Object.entries(args).filter(([, v]) => v !== undefined)));
    return now.id;
  }`)
}

// Create: a ticket, its identifier told. fields: a JSON object: title, team (its
// name), and, those set, description, state (else its backlog), assignee (me), delegate,
// project (ids), priority, dueDate (2027-01-08), labels (names)
func Create(ctx context.Context, fields string) (string, error) {
	var f map[string]json.RawMessage
	var compact bytes.Buffer
	if err := json.Unmarshal([]byte(fields), &f); err != nil || f == nil || json.Compact(&compact, []byte(fields)) != nil {
		return "", errors.New("not a JSON object: " + fields)
	}
	return JS(ctx, `async () => {
    const {team: name, state, assignee, delegate, project, dueDate, labels = [], ...fields} = `+compact.String()+`;
    const {id} = await team(name), ref = id => id && {id};
    const labelled = async name => {
      const {labels} = await ask('ListIssueLabels', {view: {type: 'Team', team: {id}}, name, select: every('id', 'name')});
      if (!labels.length) throw new Error('no label ' + name);
      return {id: labels[0].id};
    };
    const args = {...fields, team: {id}, state: ref(state) || {type: 'backlog'}, delegate: ref(delegate), project: ref(project), dueDate: dueDate && {date: dueDate},
      assignee: ref(assignee === 'me' ? (await whoami()).id : assignee), labels: labels.length ? await Promise.all(labels.map(labelled)) : undefined};
    `+mayLack("CreateIssue", "Object.fromEntries(Object.entries(args).filter(([, v]) => v !== undefined))", "create")+`
    const made = told.issue || told;
    return made.identifier || (await retrieve('Issue', [made.id], {identifier: true}))[0].identifier;
  }`)
}

// Delete: to Linear's trash, for 30 days. A portal may not let its tool
// through: told so
func Delete(ctx context.Context, id string) error {
	_, err := JS(ctx, `async () => {
    const {uuid} = await issue(`+jq.Lit(id)+`);
    `+mayLack("DeleteIssue", "{issue: {id: uuid}}", "delete")+`
    return true;
  }`)
	return err
}

// mayLack: tool run, its answer in told
func mayLack(tool, args, what string) string {
	return `let told;
    try {
      told = await ask('` + tool + `', ` + args + `);
    } catch (e) {
      throw /` + tool + `.*(not found|not a function)/i.test(String(e)) ? new Error('the MCP portal has no tool to ` + what + ` tickets') : e;
    }`
}

// Restore: out of Linear's trash
func Restore(ctx context.Context, id string) error {
	_, err := JS(ctx, `async () => {
    const {uuid} = await issue(`+jq.Lit(id)+`);
    `+mayLack("RestoreIssue", "{issue: {id: uuid}}", "restore")+`
    return true;
  }`)
	return err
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

// Comment: id: a ticket's, or project:<id>; parent: its thread's first
// comment's id, or update:<id>, a project's update
func Comment(ctx context.Context, id, body, parent string) (string, error) {
	return JS(ctx, `async () => {
    const id = `+jq.Lit(id)+`, parent = `+jq.Lit(parent)+`, after = (s, start) => s.startsWith(start) ? s.slice(start.length) : '';
    const target = after(parent, 'update:') ? {type: 'ProjectUpdate', id: after(parent, 'update:')} : parent ? {type: 'Comment', id: parent} :
      after(id, 'project:') ? {type: 'Project', id: after(id, 'project:')} : {type: 'Issue', id: (await issue(id)).uuid};
    await ask('PostComment', {target, body: `+jq.Lit(tagged(body))+`});
    return true;
  }`)
}

// EditComment: id: a comment's, or update:<id>, a project's update
func EditComment(ctx context.Context, id, body string) (string, error) {
	if update, ok := strings.CutPrefix(id, "update:"); ok {
		return JS(ctx, `async () => {
    await ask('UpdateProjectUpdate', {id: `+jq.Lit(update)+`, body: `+jq.Lit(tagged(body))+`});
    return true;
  }`)
	}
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

// heard: the comments acknowledged on ticket id
func heard(id string) []any {
	out := []any{}
	data, _ := os.ReadFile(ackedFile())
	for _, l := range strings.Split(string(data), "\n") {
		if of, comment, ok := strings.Cut(l, "\t"); ok && of == id {
			out = append(out, comment)
		}
	}
	return out
}

// Unacknowledge: comments, acknowledged on ticket id, no more
func Unacknowledge(id string, comments ...string) error {
	file := ackedFile()
	return files.Locked(file+".lock", func() error {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		lines := slices.DeleteFunc(strings.SplitAfter(string(data), "\n"), func(l string) bool {
			of, comment, _ := strings.Cut(strings.TrimSuffix(l, "\n"), "\t")
			return of == id && slices.Contains(comments, comment)
		})
		return files.Write(file, []byte(strings.Join(lines, "")), 0o644)
	})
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

// SaveProject: fields: a JSON object: status, lead (an id; me; null: none),
// priority, name, content (its page's text), addLabels (ids), removeLabels
// (names)
func SaveProject(ctx context.Context, id, fields string) (string, error) {
	var f map[string]json.RawMessage
	var compact bytes.Buffer
	if err := json.Unmarshal([]byte(fields), &f); err != nil || f == nil || json.Compact(&compact, []byte(fields)) != nil {
		return "", errors.New("not a JSON object: " + fields)
	}
	return JS(ctx, `async () => {
    const {status, lead, content, addLabels = [], removeLabels = [], ...fields} = `+compact.String()+`;
    const id = `+jq.Lit(id)+`, ref = id => id === undefined ? undefined : id && {id};
    const args = {project: {id}, ...fields, status: ref(status), lead: ref(lead === 'me' ? (await whoami()).id : lead),
      content: content === undefined ? undefined : [{type: 'replace', value: content}]};
    if (addLabels.length || removeLabels.length) { // (set whole)
      const [p] = await retrieve('Project', [id], {labels: true});
      const kept = items(p.labels).filter(l => !removeLabels.includes(own(l.name))).map(l => l.id);
      args.labels = [...new Set([...kept, ...addLabels])].map(id => ({id}));
    }
    await ask('UpdateProject', Object.fromEntries(Object.entries(args).filter(([, v]) => v !== undefined)));
    return id;
  }`)
}

// DescribeProject: SaveProject, refused when its page is no longer was
func DescribeProject(ctx context.Context, id, fields, was string) (string, error) {
	now, err := JS(ctx, `async () => {
    const [p] = await retrieve('Project', [`+jq.Lit(id)+`], {content: true});
    return p.content || '';
  }`)
	if err != nil {
		return "", err
	}
	if unsigned(now) != unsigned(was) {
		return "", errors.New("its description changed since")
	}
	return SaveProject(ctx, id, fields)
}

// UpdateProject: a status update posted. health: onTrack, atRisk, offTrack
func UpdateProject(ctx context.Context, id, health, body string) (string, error) {
	return JS(ctx, `async () => {
    await ask('CreateProjectUpdate', {projectId: `+jq.Lit(id)+`, health: `+jq.Lit(health)+`, body: `+jq.Lit(tagged(body))+`});
    return true;
  }`)
}

// ProjectStates: a line each: id, name, type, tab separated, in Linear's
// order. No tool lists them: told by the projects in each (one of none: not
// there)
func ProjectStates(ctx context.Context) (string, error) {
	return JS(ctx, `async () => {
    const found = await Promise.all(['backlog', 'planned', 'started', 'completed', 'canceled'].map(async type => {
      const {projects} = await ask('ListProjects', {view: {type: 'All'}, limit: 50, filter: {statusType: {$is: type}}, select: {status: true}});
      return Object.entries(Object.fromEntries(projects.map(p => [p.status.id, p.status.name]))).map(([id, name]) => [id, name, type].join('\t'));
    }));
    return found.flat().join('\n');
  }`)
}

// ProjectLabels: those a team's projects may have, groups left out, a line
// each: id, name, tab separated
func ProjectLabels(ctx context.Context, name string) (string, error) {
	return JS(ctx, `async () => {
    const view = {type: 'Team', team: {id: (await team(`+jq.Lit(name)+`)).id}}, out = [];
    for (let n = 0; n < 20; n++) {
      const r = await ask('ListProjectLabels', {view, limit: 50, skip: out.length, select: every('id', 'name')});
      out.push(...r.labels);
      if (!r.page || !r.page.hasMore || !r.labels.length) break;
    }
    return out.map(l => [l.id, own(l.name)].join('\t')).join('\n');
  }`)
}
