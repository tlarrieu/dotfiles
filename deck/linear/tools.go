package linear

// toolsJS: Linear's MCP tools, as deck's scripts use them: its tickets told
// by their identifiers (ABC-1), flat, whatever the tools' own shapes. The one
// place to change when Linear changes its tools.
const toolsJS = `
  const p = x => Array.isArray(x) ? JSON.parse(x[0].text) : (typeof x === 'string' ? JSON.parse(x) : x);
  const ask = async (tool, args = {}) => p(await codemode['linear_mcp_server_' + tool](args));
  const OPEN = ['triage', 'backlog', 'unstarted', 'started'], OVER = ['completed', 'canceled', 'duplicate', 'trashed'];
  // A team's, a label's name comes after its parent's: "Kind › Bug"
  const own = name => name ? name.split(' › ').pop() : name;
  // A list given a limit comes as {page, items}
  const items = l => Array.isArray(l) ? l : (l || {}).items || [];
  const every = (...names) => Object.fromEntries(names.map(n => [n, true]));
  const some = (list, n) => Array.from({length: Math.ceil(list.length / n)}, (_, i) => list.slice(i * n, i * n + n));

  const FIELDS = every('identifier', 'title', 'status', 'statusType', 'priority', 'estimate', 'dueDate', 'url', 'team', 'project',
    'parentIssue', 'labels', 'createdAt', 'startedAt', 'completedAt', 'updatedAt', 'creator', 'externalUserCreator', 'assignee',
    'delegate', 'cycleId', 'trashed', 'archivedAt');
  // Pull requests come apart from the attachments. One among these isn't the
  // ticket's: unlinked from it, or a link to a comment there
  const LINKS = {attachments: {limit: 100, select: every('title', 'url')}, pullRequests: {limit: 100, select: every('title', 'url')}};
  const STATES = {team: {select: {...every('id', 'name'), issueStates: {limit: 100, select: every('name', 'stateType')}}}};
  const RELATIONS = {relations: {limit: 100, select: {relationType: true, issue: {select: every('identifier', 'title', 'status', 'statusType')}}}};
  const SUBS = {subIssues: {limit: 250, select: every('identifier', 'statusType', 'assignee')}};
  // One deleted keeps its status: of a type of its own here, changed last then
  const issueOf = i => {
    const of = x => x || {};
    return {uuid: i.id, states: Object.fromEntries(items(of(i.team).issueStates).map(s => [s.name, s.stateType])), id: i.identifier, title: i.title, status: i.status, statusType: i.trashed ? 'trashed' : i.statusType, url: i.url,
      priority: {value: ['Urgent', 'High', 'Medium', 'Low'].indexOf(i.priority) + 1},
      estimate: i.estimate ? i.estimate.replace(/ points?$/i, '') : null, dueDate: i.dueDate,
      team: own(of(i.team).name), teamId: of(i.team).id, project: of(i.project).name, projectId: of(i.project).id,
      parentId: of(i.parentIssue).identifier, labels: items(i.labels).map(l => own(l.name)), cycleId: i.cycleId,
      createdAt: i.createdAt, startedAt: i.startedAt, completedAt: i.completedAt, updatedAt: i.trashed ? i.archivedAt : i.updatedAt,
      createdBy: of(i.creator || i.externalUserCreator).name, assignee: of(i.assignee).name, assigneeId: of(i.assignee).id,
      delegate: of(i.delegate).name, description: i.description,
      attachments: [...items(i.pullRequests), ...items(i.attachments).filter(a => !/^https:\/\/github\.com\/[^/]+\/[^/]+\/pull\/[0-9]/.test(a.url || ''))]
        .map(a => ({title: a.title, url: a.url})),
      kids: items(i.subIssues).map(k => ({id: k.identifier, statusType: k.statusType, assigneeId: of(k.assignee).id})),
      relations: items(i.relations).reduce((all, {relationType: type, issue: r}) => {
        (all[type] || all.related).push({type, id: r.identifier, title: r.title, status: r.status, statusType: r.statusType});
        return all;
      }, {blocks: [], blockedBy: [], related: []})};
  };
  const retrieve = async (type, ids, select) => (await Promise.all(some(ids, 10).map(ten => // (10: the most it takes)
    ask('RetrieveEntities', {entities: ten.map(id => ({type, id})), selectByType: {[type]: select}})))).flatMap(r => r.entities);
  // Those there are: the others left out, no error
  const issuesOf = async (ids, more = {}) => (await retrieve('Issue', ids, {...FIELDS, ...more})).map(issueOf);
  const issue = async (id, more) => {
    const [found] = await issuesOf([id], more);
    if (!found) throw new Error('no ticket ' + id);
    return found;
  };
  // next: what to skip for the next page; null: the last one
  const list = async (filter, more = {}, skip = 0, archiveMode) => {
    const r = await ask('ListIssues', {view: {type: 'All'}, filter, ...(archiveMode ? {archiveMode} : {}), limit: 50, skip, orderBy: 'createdAt', select: {...FIELDS, ...more}});
    return {issues: r.issues.map(issueOf), next: r.page.hasMore && r.issues.length ? skip + r.issues.length : null};
  };
  // Comments as asked for, then flat, a thread's replies after its first
  // (parentId)
  const talkAsked = (body = true, most = 250) => {
    const fields = {...every('id', 'createdAt', 'resolvedAt', 'author', 'authorName', 'botActor'), body};
    return {limit: most, select: {...fields, replies: {limit: most, select: fields}}};
  };
  const flat = (c, parentId) => ({id: c.id, parentId, body: c.body, createdAt: c.createdAt, resolvedAt: c.resolvedAt,
    author: c.author || {name: c.authorName || (c.botActor || {}).name || ''}});
  const talkOf = comments => items(comments).flatMap(c => [flat(c, null), ...items(c.replies).map(r => flat(r, c.id))]);
  // 0 and 100: none and all done alone, never rounded to
  const percent = ratio => ratio > 0 && ratio < 1 ? Math.min(Math.max(Math.round(ratio * 100), 1), 99) : Math.round((ratio || 0) * 100);
  const byDate = all => all.sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
  // By ticket, the oldest first
  const commentsOf = async (ids, body = true) => Object.fromEntries((await retrieve('Issue', ids, {identifier: true, comments: talkAsked(body)}))
    .map(i => [i.identifier, byDate(talkOf(i.comments))]));
  // Their authors' usernames (a comment tells their id and name alone): to
  // mention them, of the ticket's team or not (see deck's mentionsFor). Those
  // known (see usersFile) not asked again; those asked told back (found), to
  // keep. mine: deck lands on what waits on me
  // heard: those I acknowledged, each with all said before it
  const authored = async (comments, me, known, heard = []) => {
    const until = Math.max(...comments.filter(c => heard.includes(c.id)).map(c => Date.parse(c.createdAt)));
    const ids = [...new Set(comments.filter(c => c.author.type === 'User').map(c => c.author.id))].filter(id => !(id in known));
    const users = await retrieve('User', ids, {displayName: true}).catch(() => []);
    const found = Object.fromEntries(users.filter(u => u.displayName).map(u => [u.id, u.displayName]));
    const names = {...known, ...found};
    return {found, comments: comments.map(c => ({...c, mine: !!me && c.author.id === me.id, acked: Date.parse(c.createdAt) <= until, author: {...c.author, displayName: names[c.author.id] || null}}))};
  };
  // A ticket's changes, the latest 100, the oldest first. said: words and
  // values in turn, the values there tagged (<user id="…" label="Ada" />) or
  // quoted. by: '' for what no one did; by's id beside it, to tell mine
  const historyOf = async id => eventsOf(await ask('QueryIssueActivity', {issues: [{id}], include: ['history'], limit: 100}));
  const eventsOf = r => {
    const {timeline} = r.results ? r.results[0] : r; // (one asked: not in a list)
    const plain = s => s.replace(/&quot;/g, '"').replace(/&#39;|&apos;/g, "'").replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&');
    const tag = /<([\w-]+) id="[^"]*" label="([^"]*)"\s*\/>/g;
    const untagged = (s, mark = '') => s.replace(tag, (_, kind, label) => mark + plain(/label|team/.test(kind) ? own(label) : label) + mark);
    return timeline.map(e => {
      const text = (e.description || '').replace(/^Added attachment$/, 'Linked an attachment')
        .replace(/^Added attachment /, 'Linked ').replace(/^(Added|Removed) (labels?):/, '$1 $2').replace(/^(Linked|Unlinked) customer need/, '$1 a customer need')
        .replace(/^Updated (description|project content)/, 'Updated the description').replace(/^(Assigned|Reassigned|Unassigned|Delegated|Marked|Moved|Added|Removed) (?=(to|from|as) )/, '$1 it ')
        .replace(/^Changed status from /, 'Moved from ');
      const said = e.actor && text === 'Assigned it to ' + e.actor ? 'Self-assigned it' : tag.test(text) ? untagged(text, '\x01') : text.replace(/"([^]+?)"(?= to "|$)/g, '\x01$1\x01');
      tag.lastIndex = 0;
      return {kind: e.type, at: e.at, byId: ((e.actor || '').match(/^<user id="([^"]*)"/) || [])[1], by: / was resolved$/.test(text) ? '' : untagged(e.actor || '') || 'someone', said: said.split('\x01')};
    }).reverse();
  };
  // Those of my inbox since (a date) telling a mention, the latest first; one
  // archived there is gone. A mention: its comment's id (in a description: the
  // notification's). Asked by category: else a ticket tells its latest alone
  const mentionsSince = async since => {
    const out = [];
    for (let n = 0; n < 6; n++) {
      const r = await ask('ListInboxNotifications', {categories: ['mentions'], cutoffAt: since.toISOString(), limit: 50, skip: n * 50,
        select: every('id', 'createdAt', 'inboxUrl', 'subject')});
      out.push(...r.notifications);
      if (!r.page.hasMore) break;
    }
    return out.flatMap(n => {
      const [, id] = (n.inboxUrl || '').match(/\/issue\/([^/]+)\//) || []; // (a pull request's: none)
      const of = n.subject || {};
      return id ? [{id, mention: of.type === 'Comment' ? of.id : n.id, at: Date.parse(n.createdAt)}] : [];
    });
  };
  const whoami = async () => {
    const {user} = await ask('GetCurrentUser', {select: {...every('id', 'name', 'displayName'), teams: {limit: 100, select: every('id', 'name', 'key')}}});
    return {...user, teams: items(user.teams).map(t => ({...t, name: own(t.name)}))};
  };
  // Each team's current cycle, by their ids; null: none
  const cyclesOf = async teams => Object.fromEntries(await Promise.all(teams.map(async id => {
    const {cycles} = await ask('ListCycles', {team: {id}, selector: {type: 'active'}, limit: 1, select: {id: true}});
    return [id, cycles.length ? cycles[0].id : null];
  })));
  const team = async (name, more = {}) => {
    const {teams} = await ask('ListTeams', {query: name, limit: 50, select: {id: true, name: true, ...more}});
    const found = teams.find(t => t.name === name) || teams.find(t => own(t.name) === name);
    if (!found) throw new Error('no team ' + name);
    return found;
  };
`
