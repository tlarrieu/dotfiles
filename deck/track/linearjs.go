package track

// The JavaScript the Linear trackers have the portal run, word for word.

// sessionJS: sessionOf(<ticket id>, <its delegate's name>): the state of
// the agent's latest session on it
const sessionJS = `
  const sessionOf = async (id, delegate) => {
    if (!delegate) return null;
    const r = p(await codemode.linear_mcp_server_list_comments({issueId: id, limit: 100, orderBy: "createdAt"}));
    const all = (r.comments || r).slice().sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
    const root = all.filter(c => !c.parentId && /^This thread is for an agent session with /.test(c.body || "")).pop();
    if (!root) return null;
    const thread = all.filter(c => c.parentId === root.id), last = thread[thread.length - 1] || root;
    const at = Math.floor(Date.parse(last.createdAt) / 1000);
    return ((last.author || {}).name === delegate ? "done:" : "running:") + at;
  };`

const mineJS = `
  const mineOf = me => c => {
    const author = (c.author && c.author.id) || c.authorId;
    if (!me) return false;
    if (author) return !!me.id && author === me.id;
    return !!c.author && !!c.author.name && c.author.name === me.name;
  };`

// issuesJS: linear-issues' (LINKED, SHOWN, FLAGGED, ACKED: the tickets my pull
// requests name, those an open one does, those with a feature flag to enable, the talk
// acknowledged, as JSON; SESSION_MINE: sessionJS, mineJS)
const issuesJS = `async () => {
  const linked = LINKED, shown = new Set(SHOWN), flagged = FLAGGED, acked = new Set(ACKED);SESSION_MINE
  const fields = ["title", "status", "statusType", "priority", "estimate", "dueDate", "url", "team", "teamId",
                  "project", "parentId", "labels", "startedAt", "createdAt", "createdBy", "updatedAt", "cycleId", "delegate"];
  const pages = async state => {
    const out = [];
    for (let cursor, n = 0; n < 5; n++) {
      const r = p(await codemode.linear_mcp_server_list_issues({assignee: "me", state, limit: 100, fields, cursor}));
      out.push(...r.issues);
      if (!r.hasNextPage) break;
      cursor = r.cursor;
    }
    return out;
  };
  // Talk: mine done lately (30 days), someone else having commented since, the
  // last word not mine (my reply: done with): listed again (talk), to
  // answer; its latest comment acknowledged (e in deck, see
  // linear_acknowledge): not, till another. Comments asked of those changed
  // since done alone (a comment changes its ticket updatedAt). Mine: see
  // mineJS. Asked from the start, side by side with the rest (done
  // ones: none of those listed otherwise, open)
  const month = Date.now() - 30 * 24 * 3600 * 1000;
  const meAsked = codemode.linear_mcp_server_get_user({query: "me"}).then(p).catch(() => null);
  const talked = (async () => {
    const [done, me] = await Promise.all([
      codemode.linear_mcp_server_list_issues({assignee: "me", state: "completed", updatedAt: "-P30D", limit: 100,
                                              fields: [...fields, "completedAt"]}).then(p).then(r => r.issues || []).catch(() => []),
      meAsked]);
    const said = mineOf(me);
    return (await Promise.all((me ? done : []).filter(i => Date.parse(i.completedAt) > month &&
                                                      Date.parse(i.updatedAt) - Date.parse(i.completedAt) > 5000).map(async i => {
      let all;
      try {
        const r = p(await codemode.linear_mcp_server_list_comments({issueId: i.id, limit: 50, orderBy: "createdAt"}));
        all = r.comments || r;
      } catch (e) { return null; }
      const since = all.filter(c => Date.parse(c.createdAt) > Date.parse(i.completedAt))
        .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
      const last = since[since.length - 1];
      if (!last || said(last) || acked.has(i.id + " " + last.id)) return null;
      return {...i, mine: true, talk: last.id};
    }))).filter(Boolean);
  })();
  const issues = (await Promise.all(["triage", "backlog", "unstarted", "started"].map(pages))).flat()
    .map(i => ({...i, mine: true}));
  // Each listed one, as soon as it is: its team current cycle (once a
  // team), the pull requests attached to it (by the GitHub integration, or
  // pasted: their URLs, their state asked of GitHub below), asked side by
  // side with what follows
  const pull = /^https:\/\/github\.com\/([^/]+\/[^/]+)\/pull\/([0-9]+)/;
  const prsOf = full => (full.attachments || []).map(a => (a.url || "").match(pull)).filter(Boolean).map(m => m[1] + "#" + m[2]);
  const cycles = {}, pending = [];
  const known = i => {
    if (i.teamId && !(i.teamId in cycles)) {
      cycles[i.teamId] = codemode.linear_mcp_server_list_cycles({teamId: i.teamId, type: "current"}).then(p).then(c => {
        const list = Array.isArray(c) ? c : (c.cycles || []);
        return list.length ? list[0].id : null;
      });
    }
    if (i.linked || i.flagged) i.prs = prsOf(i);
    else pending.push(codemode.linear_mcp_server_get_issue({id: i.id}).then(p).then(full => { i.prs = prsOf(full); }));
  };
  issues.forEach(known);
  // Their sub-issues, whoever they are assigned to: how many, how many
  // done; the open ones of no one listed too (under their parent, in deck)
  const listed = new Set(issues.map(i => i.id));
  const subs = async list => {
    const found = [];
    await Promise.all(list.map(async i => {
      const r = p(await codemode.linear_mcp_server_list_issues({parentId: i.id, limit: 250,
                                                                 fields: [...fields, "assigneeId"]}));
      // Done as Linear counts them: completed, canceled, duplicate
      const kids = r.issues || [], over = k => ["completed", "canceled", "duplicate"].includes(k.statusType);
      i.subs = kids.length ? kids.filter(over).length + "/" + kids.length : null;
      for (const k of kids) {
        if (k.assigneeId || over(k) || listed.has(k.id)) continue;
        listed.add(k.id);
        found.push({...k, mine: false});
        known(found[found.length - 1]);
      }
    }));
    return found;
  };
  for (let found = await subs(issues), depth = 0; found.length && depth < 3; depth++) {
    issues.push(...found);
    found = await subs(found);
  }
  // Those talked about (see talked, asked from the start), not listed yet
  for (const i of await talked) {
    if (listed.has(i.id)) continue;
    listed.add(i.id);
    issues.push(i);
    known(i);
  }
  // Those with a flag to enable, not listed yet: done or not, whoever's
  await Promise.all(flagged.filter(id => !listed.has(id)).map(async id => {
    let full;
    try { full = p(await codemode.linear_mcp_server_get_issue({id})); } catch (e) { return; }
    const me = await meAsked;
    if (!full || listed.has(full.id)) return;
    listed.add(full.id);
    issues.push({...full, mine: !!me && full.assigneeId === me.id, flagged: true});
    known(issues[issues.length - 1]);
  }));
  // Those my pull requests name, not listed yet, still open, or closed with a
  // pull request naming them open yet (a mention naming no ticket, utf-8 say:
  // left out), as get_issue tells them (no parent, cycle nor estimate
  // there), their pull requests with them
  await Promise.all(linked.filter(id => !listed.has(id)).map(async id => {
    let full;
    try { full = p(await codemode.linear_mcp_server_get_issue({id})); } catch (e) { return; }
    const over = full && ["completed", "canceled", "duplicate"].includes(full.statusType);
    const me = over && await meAsked; // (an open one of mine: listed already)
    if (!full || over && !shown.has(id) || listed.has(full.id)) return;
    listed.add(full.id);
    issues.push({...full, mine: !!me && full.assigneeId === me.id, linked: true});
    known(issues[issues.length - 1]);
  }));
  await Promise.all(pending);
  // Talk on mine in validation (waiting on others, see Waits in deck): the
  // last word of someone else, not acknowledged: its id (talk), to answer
  // (deck lists them only then, once shipped)
  const me = await meAsked, said = mineOf(me);
  await Promise.all(issues.filter(i => i.mine && me && i.statusType === "started" && /validation/i.test(i.status || "")).map(async i => {
    let all;
    try {
      const r = p(await codemode.linear_mcp_server_list_comments({issueId: i.id, limit: 50, orderBy: "createdAt"}));
      all = r.comments || r;
    } catch (e) { return; }
    const last = all.slice().sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt)).pop();
    if (last && !said(last) && !acked.has(i.id + " " + last.id)) i.talk = last.id;
  }));
  // The sessions of their agents, those delegated (see sessionJS)
  await Promise.all(issues.map(async i => { i.session = await sessionOf(i.id, i.delegate); }));
  for (const team in cycles) cycles[team] = await cycles[team];
  return issues.map(i => ({...i, description: undefined, attachments: undefined, stateHistory: undefined,
                            cycle: cycles[i.teamId] === undefined || cycles[i.teamId] === null ? null
                                   : i.cycleId === cycles[i.teamId]}));
}`

// The JavaScript of linear-projects: ticketJS, its --ticket's (IDS: the
// tickets', as JSON; CLOSED_SECONDS: closedWithin, in seconds); spacesJS,
// the spaces of mine, my teams' current cycles; pageJS, a page of a
// space's tickets (ARGS: me, by, id, space, state, cursor, as JSON;
// CLOSED_WITHIN: closedWithin); cyclesJS, teams' current cycles (TEAMS:
// their ids, as JSON). SESSION: sessionJS

const ticketJS = `async () => {
    const ids = IDS;SESSION
    const [me, issues] = await Promise.all([
      codemode.linear_mcp_server_get_user({query: "me"}).then(p),
      Promise.all(ids.map(id => codemode.linear_mcp_server_get_issue({id}).then(p)))]);
    // Their delegates, get_issue not telling: found by their ids (a search)
    const delegates = await Promise.all(ids.map(async id => {
      const r = p(await codemode.linear_mcp_server_list_issues({query: id, limit: 5, fields: ["delegate"]}));
      return ((r.issues || []).find(i => i.id === issues[ids.indexOf(id)].id) || {}).delegate || null;
    }));
    const sessions = await Promise.all(issues.map((i, n) => sessionOf(i.id, delegates[n])));
    const since = Date.now() - CLOSED_SECONDS * 1000;
    return issues.map((i, n) => ({open: ["triage", "backlog", "unstarted", "started"].includes(i.statusType) ||
                                   Date.parse(i.updatedAt) >= since,
      space: i.projectId ? "project:" + i.projectId : "team:" + i.teamId,
      row: [i.updatedAt, i.id, i.title, i.status, i.statusType, (i.priority || {}).value || 0,
            i.estimate && typeof i.estimate === "object" ? i.estimate.value : i.estimate, i.dueDate, i.url, i.team,
            i.project, i.projectId ? "project:" + i.projectId : "team:" + i.teamId, i.parentId,
            (i.labels || []).map(l => typeof l === "object" ? l.name : l).join(","),
            i.assigneeId === me.id ? "me" : i.assignee, i.startedAt, null, null, delegates[n], sessions[n], i.createdAt, i.createdBy]}));
  }`

const spacesJS = `async () => {
  const [me, all] = await Promise.all([codemode.linear_mcp_server_get_user({query: "me"}).then(p),
                                       codemode.linear_mcp_server_list_projects({member: "me", limit: 50}).then(p)]);
  const projects = (all.projects || all).filter(x => !["completed", "canceled"].includes((x.status || {}).type))
    .sort((a, b) => (a.status.type === "started" ? 0 : 1) - (b.status.type === "started" ? 0 : 1))
    .map(x => ({id: x.uuid || x.id, name: x.name, status: x.status.name, url: x.url, teams: (x.teams || []).map(t => t.name)}));
  // My teams current cycles, while at it (see cycles)
  const cycles = {};
  await Promise.all((me.teams || []).map(async t => {
    const c = p(await codemode.linear_mcp_server_list_cycles({teamId: t.id, type: "current"}));
    const list = Array.isArray(c) ? c : (c.cycles || []);
    cycles[t.id] = list.length ? list[0].id : null;
  }));
  return {me: me.id, projects, teams: (me.teams || []).map(t => ({id: t.id, name: t.name, key: t.key})), cycles};
}`

const pageJS = `async () => {
    const [me, by, id, space, state, start] = ARGS;SESSION
    const fields = ["title", "status", "statusType", "priority", "estimate", "dueDate", "url", "team",
                    "project", "projectId", "parentId", "labels", "updatedAt", "assigneeId", "assignee", "teamId",
                    "startedAt", "createdAt", "createdBy", "cycleId", "delegate"];
    const closed = ["completed", "canceled", "duplicate"].includes(state) ? {updatedAt: "CLOSED_WITHIN"} : {};
    const rows = [];
    let cursor = start === "-" ? null : start, limit = by === "team" ? 250 : 40;
    for (let n = 0; n < 30; n++) {
      const r = p(await codemode.linear_mcp_server_list_issues({[by]: id, state, limit, fields, ...closed,
                                                                ...(cursor ? {cursor} : {})}));
      const kept = (r.issues || []).filter(i => by === "project" || (!i.projectId && i.teamId === id));
      if (rows.length + kept.length > 59 && limit > 40) { limit = 40; continue; }
      const sessions = await Promise.all(kept.map(i => sessionOf(i.id, i.delegate)));
      rows.push(...kept.map((i, n) => [
        i.updatedAt, i.id, i.title, i.status, i.statusType, (i.priority || {}).value || 0, i.estimate, i.dueDate, i.url,
        i.team, i.project, space, i.parentId, (i.labels || []).map(l => typeof l === "object" ? l.name : l).join(","),
        i.assigneeId === me ? "me" : i.assignee, i.startedAt, i.cycleId, i.teamId, i.delegate, sessions[n], i.createdAt, i.createdBy]));
      if (!r.hasNextPage) return {rows: JSON.stringify(rows), next: null};
      cursor = r.cursor;
      if (rows.length >= 20) break;
    }
    return {rows: JSON.stringify(rows), next: cursor};
  }`

const cyclesJS = `async () => {
    const out = {};
    await Promise.all(TEAMS.map(async team => {
      const c = p(await codemode.linear_mcp_server_list_cycles({teamId: team, type: "current"}));
      const list = Array.isArray(c) ? c : (c.cycles || []);
      out[team] = list.length ? list[0].id : null;
    }));
    return out;
  }`
