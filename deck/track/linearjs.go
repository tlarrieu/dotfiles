package track

// The JavaScript the Linear trackers have the portal run, word for word.

// sessionJS: sessionsOf(<tickets>): the state of their agents' latest sessions,
// by ticket (those delegated)
const sessionJS = `
  const sessionsOf = async tickets => {
    const delegated = tickets.filter(i => i.delegate), talk = await commentsOf(delegated.map(i => i.id), {limit: 200}), out = {};
    for (const {id, delegate} of delegated) {
      const all = talk[id] || [];
      const root = all.filter(c => !c.parentId && /^This thread is for an agent session with /.test(c.body || "")).pop();
      if (!root) continue;
      const last = all.filter(c => c.parentId === root.id).pop() || root;
      out[id] = (last.author.name === delegate ? "done:" : "running:") + Math.floor(Date.parse(last.createdAt) / 1000);
    }
    return out;
  };`

// issuesJS: linear-issues' (FOLLOWED, PULLS, FLAGGED, ACKED, AWAY, KNOWN: the tickets of my
// duty, the pull requests deck shows, the tickets with a feature flag to enable, the talk
// acknowledged, the tickets archived, the mentions listed last, as JSON; SESSION: sessionJS)
const issuesJS = `async () => {
  const pulls = PULLS, flagged = FLAGGED, acked = new Set(ACKED), away = AWAY, known = KNOWN;SESSION
  const FULL = {...LINKS, ...SUBS}, over = i => OVER.includes(i.statusType);
  const pull = /^https:\/\/github\.com\/([^/]+\/[^/]+)\/pull\/([0-9]+)/;
  // The tickets Linear links each to; one it doesn't know: not there
  const linksAsked = retrieve("PullRequest", [...new Set(pulls.map(p => p.pr).filter(Boolean))].map(p => "https://github.com/" + p.replace("#", "/pull/")),
    {url: true, linkedIssues: true}).then(all => Object.fromEntries(all.map(p => [p.url.match(pull).slice(1, 3).join("#"), (p.linkedIssues || []).map(l => l.issue.identifier)])));
  linksAsked.catch(() => {}); // told where it's awaited
  const pages = async (filter, most) => {
    const out = [];
    for (let n = 0, skip = 0; n < most && skip !== null; n++) {
      const r = await list({assignee: {$is: "current"}, ...filter}, FULL, skip);
      out.push(...r.issues);
      skip = r.next;
    }
    return out;
  };
  // Talk: the last word on one of mine someone else's: its comment's id, to
  // answer. since: said after it
  const talkOn = async (tickets, since = () => 0) => {
    const me = await meAsked, talk = me ? await commentsOf(tickets.map(i => i.id), {limit: 1}) : {}, out = {};
    for (const i of tickets) {
      const last = (talk[i.id] || []).filter(c => Date.parse(c.createdAt) > since(i)).pop();
      if (last && last.author.id !== me.id) out[i.id] = last.id;
    }
    return out;
  };
  const isAcked = (id, comment) => acked.has(id + " " + comment);
  // When someone, neither me nor an agent, last spoke on those archived (null:
  // not told), my own word since or not
  const spokenOf = async () => {
    if (!away.length) return {};
    const [me, talk, tickets] = await Promise.all([meAsked, commentsOf(away, {limit: 200}), issuesOf(away)]), out = {};
    if (!me) return null;
    for (const i of tickets) {
      const last = (talk[i.id] || []).filter(c => c.author.id && c.author.id !== me.id && c.author.name !== i.delegate &&
        !/^This thread is for an agent session with /.test(c.body || "")).pop();
      if (last) out[i.id] = Math.floor(Date.parse(last.createdAt) / 1000);
    }
    return out;
  };
  // Mine done lately (30 days), talked about since: listed again.
  // Comments asked of those changed since done alone (a comment changes its
  // ticket updatedAt). Asked from the start, side by side with the rest
  // (none of those listed otherwise, open)
  const month = Date.now() - 30 * 24 * 3600 * 1000;
  const meAsked = whoami().catch(() => null);
  // A team of mine tagged in a comment: no mention to Linear's inbox, nor
  // anything it finds. Looked for in my teams' tickets, and those I follow. A
  // project's tag links to it, pinging no one: not one
  const teamsNamed = async () => {
    const me = await meAsked;
    if (!me) return [];
    const ours = new Set(me.teams.map(x => x.id)), ids = new Set();
    const where = [{team: {$is: "myTeams"}}, {subscribers: {$contains: "current"}}];
    await Promise.all(where.map(async filter => {
      for (let n = 0, skip = 0; n < 8; n++) {
        const r = await ask("ListIssues", {view: {type: "All"}, filter: {...filter, updatedAt: {$after: "-P30D"}}, limit: 50, skip,
          orderBy: "updatedAt", select: {identifier: true}});
        r.issues.forEach(i => ids.add(i.identifier));
        if (!r.page.hasMore) break;
        skip += r.issues.length;
      }
    }));
    const tags = body => [...(body || "").matchAll(/<team\b[^>]*?\bid="([^"]+)"/g)].some(m => ours.has(m[1]));
    return Object.entries(await commentsOf([...ids])).flatMap(([id, all]) => all
      .filter(c => c.author.id !== me.id && Date.parse(c.createdAt) > month && tags(c.body))
      .map(c => ({id, mention: c.id, at: Date.parse(c.createdAt)})));
  };
  // Failing, the tickets are told all the same: these as last known
  let unheard = null;
  const missed = e => { unheard = String((e || {}).message || e); };
  const namedAsked = Promise.all([mentionsSince(new Date(month)), teamsNamed()].map(asked => asked.catch(e => { missed(e); return []; })))
    .then(all => all.flat());
  const spoken = spokenOf().catch(e => { missed(e); return null; });
  const talked = (async () => {
    const done = (await pages({statusType: {$is: "completed"}, updatedAt: {$after: "-P30D"}}, 2))
      .filter(i => Date.parse(i.completedAt) > month && Date.parse(i.updatedAt) - Date.parse(i.completedAt) > 5000);
    const talk = await talkOn(done, i => Date.parse(i.completedAt));
    return done.filter(i => talk[i.id]).map(i => ({...i, mine: true, talk: talk[i.id], heard: isAcked(i.id, talk[i.id])}));
  })().catch(() => []);
  const issues = [], listed = new Set();
  const add = (all, as) => {
    const fresh = all.filter(i => !listed.has(i.id) && listed.add(i.id)).map(i => ({...i, ...as(i)}));
    issues.push(...fresh);
    return fresh;
  };
  let found = add(await pages({statusType: {$is: OPEN}}, 10), () => ({mine: true}));
  // Their sub-issues, whoever they are assigned to: how many, how many
  // done, as Linear counts them; the open ones of no one listed too (under
  // their parent, in deck)
  for (let depth = 0; found.length; depth++) {
    for (const i of found) i.subs = i.kids.length ? i.kids.filter(over).length + "/" + i.kids.length : null;
    if (depth === 3) break;
    const ids = found.flatMap(i => i.kids).filter(k => !k.assigneeId && !over(k) && !listed.has(k.id)).map(k => k.id);
    found = add(await issuesOf([...new Set(ids)], FULL), () => ({mine: false}));
  }
  add(await talked, () => ({}));
  // Mentioned: till closed. Answered once I say something there, or
  // acknowledge it
  const named = {};
  for (const n of [...known, ...await namedAsked]) if (!(named[n.id] && named[n.id].at > n.at)) named[n.id] = n;
  for (const n of Object.values(named)) n.was = known.some(k => k.id === n.id && k.mention === n.mention && k.answered);
  for (const n of Object.values(named)) n.answered = isAcked(n.id, n.mention);
  const answers = Object.keys(named).length ? await commentsOf(Object.keys(named), {limit: 1}).catch(e => {
    missed(e);
    for (const n of Object.values(named)) n.answered = n.answered || n.was;
    return {};
  }) : {}, self = await meAsked;
  for (const [id, all] of Object.entries(answers))
    if (self && all.some(c => c.author.id === self.id && Date.parse(c.createdAt) > named[id].at)) named[id].answered = true;
  // Those with a flag to enable, done or not; those of the pull requests
  // shown, still open, or closed with one of these open yet (a name that's no
  // ticket's, utf-8 say: left out); whoever's
  const links = await linksAsked, ticketsOf = p => links[p.pr] || p.names;
  const linked = [...FOLLOWED, ...pulls.flatMap(ticketsOf)], shown = new Set(pulls.filter(p => p.open).flatMap(ticketsOf));
  const others = [...new Set([...flagged, ...linked, ...Object.keys(named)])].filter(id => !listed.has(id));
  const me = await meAsked, told = (await issuesOf(others, FULL)).filter(i => i.statusType !== "trashed");
  const mine = i => !!me && i.assigneeId === me.id;
  add(told.filter(i => flagged.includes(i.id)), i => ({mine: mine(i), flagged: true}));
  add(told.filter(i => named[i.id] && !over(i)), i => ({mine: mine(i)}));
  add(told.filter(i => !over(i) || shown.has(i.id)), i => ({mine: mine(i), linked: true}));
  // Mine in validation wait on others (see Waits in deck): talked about,
  // they no longer do
  const waiting = issues.filter(i => i.mine && !i.talk && i.statusType === "started" && /validation/i.test(i.status || ""));
  const [talk, sessions, cycles] = await Promise.all([talkOn(waiting).catch(() => ({})), sessionsOf(issues),
    cyclesOf([...new Set(issues.map(i => i.teamId).filter(Boolean))])]);
  const mention = i => {
    const n = !over(i) && named[i.id];
    return n ? {mention: n.mention, named: Math.floor(n.at / 1000), answered: n.answered ? "yes" : "no"} : {};
  };
  const said = await spoken;
  for (const id in talk) if (isAcked(id, talk[id])) delete talk[id]; // open: listed all the same
  return {links, unheard, said, issues: issues.map(({attachments, kids, relations, uuid, ...i}) => ({...i, talk: i.talk || talk[i.id], ...mention(i), session: sessions[i.id],
    prs: [...new Set(attachments.map(a => (a.url || "").match(pull)).filter(Boolean).map(m => m[1] + "#" + m[2]))],
    cycle: cycles[i.teamId] ? i.cycleId === cycles[i.teamId] : null}))};
}`

// The JavaScript of linear-projects: ticketJS, its --ticket's (IDS: the
// tickets', as JSON; CLOSED_SECONDS: closedWithin, in seconds); spacesJS,
// the spaces of mine, my teams' current cycles; pageJS, a page of a
// space's tickets (ARGS: me, by, id, space, state, where it starts, as JSON;
// CLOSED_WITHIN: closedWithin); factsJS, what's told of projects; cyclesJS, teams' current cycles (TEAMS:
// their ids, as JSON). SESSION: sessionJS, ROW: rowJS

// rowJS: a ticket's row, as ticketLine reads it
const rowJS = `
  const rowOf = (i, me, session) => [i.updatedAt, i.id, i.title, i.status, i.statusType, i.priority.value, i.estimate, i.dueDate, i.url,
    i.team, i.project, i.projectId ? "project:" + i.projectId : "team:" + i.teamId, i.parentId, i.labels.join(","),
    i.assigneeId === me ? "me" : i.assignee, i.startedAt, i.cycleId, i.teamId, i.delegate, session, i.createdAt, i.createdBy];`

const ticketJS = `async () => {
    const ids = IDS;SESSIONROW
    const [me, issues] = await Promise.all([whoami(), Promise.all(ids.map(id => issue(id)))]);
    const sessions = await sessionsOf(issues), since = Date.now() - CLOSED_SECONDS * 1000;
    return issues.map(i => ({open: [...OPEN, "trashed"].includes(i.statusType) || Date.parse(i.updatedAt) >= since, row: rowOf(i, me.id, sessions[i.id])}));
  }`

const spacesJS = `async () => {
  const [me, all] = await Promise.all([whoami(), ask("ListProjects", {view: {type: "All"}, limit: 50,
    filter: {members: {$contains: "current"}, statusType: {$not: ["completed", "canceled"]}},
    select: {...every("id", "name", "status", "statusType", "url"), teams: {limit: 50, select: {name: true}}}})]);
  const projects = all.projects.sort((a, b) => (a.statusType === "started" ? 0 : 1) - (b.statusType === "started" ? 0 : 1))
    .map(x => ({id: x.id, name: x.name, status: x.status.name, url: x.url, teams: items(x.teams).map(t => own(t.name))}));
  return {me: me.id, projects, teams: me.teams, cycles: await cyclesOf(me.teams.map(t => t.id))};
}`

// (a call's rows: what its answer holds, packed)
const pageJS = `async () => {
    const [me, by, id, space, state, start] = ARGS;SESSIONROW
    const trash = state === "trashed"; // (Linear's, of 30 days)
    const filter = {[by]: {$is: id}, ...(trash ? {} : {statusType: {$is: state}}),
      ...(OVER.includes(state) && !trash ? {updatedAt: {$after: "CLOSED_WITHIN"}} : {})};
    const rows = [];
    let next = start === "-" ? 0 : Number(start);
    while (next !== null && rows.length < 40) {
      const r = await list(filter, {}, next, trash ? "trashed" : undefined);
      const kept = r.issues.filter(i => by === "project" || i.teamId === id); // (a team's: its sub-teams' too)
      const sessions = await sessionsOf(kept);
      rows.push(...kept.map(i => rowOf(i, me, sessions[i.id])));
      next = r.next;
    }
    return {rows: JSON.stringify(rows), next: next === null ? null : String(next)};
  }`

// factsJS: projects' rows, as projectLine reads them, mine or not (ARGS: me,
// their ids, as JSON). said: when someone else last wrote there, an update or
// a comment
const factsJS = `async () => {
    const [me, ids] = ARGS;
    const word = every('createdAt', 'author'), talk = {limit: 100, select: {...word, replies: {limit: 100, select: word}}};
    const all = await retrieve('Project', ids, {...every('name', 'url', 'status', 'statusType', 'priority', 'health', 'progressRatio', 'targetDate', 'lead'),
      teams: {limit: 50, select: {name: true}}, comments: talk, updates: {limit: 50, select: {...word, comments: talk}}});
    const words = list => items(list).flatMap(w => [w, ...words(w.comments), ...words(w.replies)]);
    const last = p => Math.max(0, ...[...words(p.comments), ...words(p.updates)].filter(w => (w.author || {}).id !== me).map(w => Date.parse(w.createdAt)));
    return all.map(p => [p.id, p.name, (p.status || {}).name, p.statusType, ['Urgent', 'High', 'Medium', 'Low'].indexOf(p.priority) + 1, p.targetDate, p.url,
      items(p.teams).map(t => own(t.name)).join(','), (p.lead || {}).id === me ? 'me' : (p.lead || {}).name, p.health,
      percent(p.progressRatio), Math.floor(last(p) / 1000) || null]);
  }`

const cyclesJS = `async () => cyclesOf(TEAMS)`
