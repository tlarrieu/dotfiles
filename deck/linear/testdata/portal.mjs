// A fake portal: a line in ({db, code}), the code run on that Linear, a line
// out ({ok, calls} or {error}; calls: what changed it). As strict as Linear's
// MCP tools on what they're asked. db: tickets told flat, by identifier
import { createInterface } from "node:readline";

const FIELDS = {
  Issue: "id identifier title status statusType priority estimate dueDate url team project parentIssue labels createdAt startedAt completedAt updatedAt creator externalUserCreator assignee delegate cycleId archivedAt trashed description relations attachments pullRequests subIssues comments",
  Comment: "id body createdAt resolvedAt author authorName botActor replies",
  User: "id name displayName email role teams",
  Team: "id name key issueStates",
  Project: "id name url status statusType teams priority health progressRatio targetDate lead updates comments description content startDate createdAt creator initiatives labels members milestones documents links",
  Milestone: "id name status progressRatio targetDate url",
  Update: "id createdAt url author health body comments",
  Notification: "id createdAt inboxUrl subject", Cycle: "id", PullRequest: "id url linkedIssues", State: "id name stateType", Label: "id name isGroup", Link: "id title url", Relation: "relationType direction issue",
};
const KINDS = { subIssues: "Issue", comments: "Comment", updates: "Update", replies: "Comment", teams: "Team", issueStates: "State", attachments: "Link", pullRequests: "Link", labels: "Label", milestones: "Milestone", documents: "Link", links: "Link", relations: "Relation" };
const fail = why => { throw new Error("Input validation error: " + why); };
const only = (args, ...known) => { for (const k in args) if (!known.includes(k)) fail("Unrecognized key: " + k); };

const window = (all, { limit, skip = 0, offset = skip }, cap = limit) => {
  const some = all.slice(offset, offset + Math.min(limit, cap));
  return { page: { offset, count: some.length, totalCount: all.length, hasMore: offset + some.length < all.length }, some };
};

// The fields asked for alone; a list given a limit: windowed
const pick = (kind, x, select) => {
  const out = { id: x.id };
  for (const [field, how] of Object.entries(select)) {
    if (!FIELDS[kind].split(" ").includes(field)) fail(kind + ": unknown field " + field);
    const v = x[field] ?? null;
    if (kind === "Relation" && how.select) { out[field] = pick("Issue", v, how.select); continue; }
    if (how === true || !Array.isArray(v)) { out[field] = typeof v === "string" && how.limit ? v.slice(0, how.limit) : v; continue; }
    only(how, "select", "limit", "offset");
    if (how.limit > 250) fail(field + ": limit");
    const shown = v.map(i => how.select ? pick(KINDS[field], i, how.select) : i);
    if (!how.limit) { out[field] = shown; continue; }
    const { page, some } = window(shown, { limit: how.limit, offset: how.offset });
    out[field] = { page, items: some };
  }
  return out;
};

const linear = (db, calls) => {
  const ref = (id, name) => id || name ? { id: id || "id of " + name, name } : null;
  const kidOf = i => ({ ...present(i), subIssues: undefined });
  const comments = id => {
    const all = ((db.comments || {})[id] || []).map(c => ({ ...c, author: c.author && { type: "User", ...c.author } }));
    return all.filter(c => !c.parentId).map(c => ({ ...c, replies: all.filter(r => r.parentId === c.id) }))
      .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
  };
  const present = i => ({
    ...i, trashed: !!i.archivedAt, id: "uuid-" + i.id, identifier: i.id, priority: i.priority ? i.priority.name : "No priority",
    estimate: i.estimate == null ? null : i.estimate + " Points", team: { ...ref(i.teamId, "Parent › " + i.team), issueStates: { items: (teams.find(t => t.id === i.teamId) || {}).issueStates || [] } }, project: ref(i.projectId, i.project),
    parentIssue: i.parentId ? { id: "uuid-" + i.parentId, identifier: i.parentId } : null,
    labels: (i.labels || []).map(l => ({ id: "label-" + l, name: "Kind › " + l })), creator: ref("", i.createdBy),
    assignee: ref(i.assigneeId, i.assignee), delegate: ref("", i.delegate), comments: comments(i.id),
    attachments: (i.attachments || []).filter(a => !a.linked), pullRequests: (i.attachments || []).filter(a => a.linked),
    relations: (i.relations || []).map(r => ({ relationType: r.type, issue: { identifier: r.id, title: r.title, status: r.status, statusType: r.statusType } })),
    get subIssues() { return db.issues.filter(k => k.parentId === i.id).map(kidOf); },
  });
  const days = s => Date.now() - Number(s.match(/^-P(\d+)D$/)[1]) * 24 * 3600 * 1000;
  const holds = {
    assignee: (i, { $is }) => $is === "current" && i.assigneeId === db.me.id,
    statusType: (i, { $is }) => [$is].flat().includes(i.statusType),
    updatedAt: (i, { $after }) => Date.parse(i.updatedAt) >= days($after),
    subscribers: (i, { $contains }) => $contains === "current" && (i.subscribers || []).includes(db.me.id),
    team: (i, { $is }) => $is === "myTeams" ? (db.me.teams || []).some(t => t.id === i.teamId) : i.teamId === $is || ((db.under || {})[$is] || []).includes(i.teamId),
    project: (i, { $is }) => $is === "missing" ? !i.projectId : i.projectId === $is,
  };
  const teams = db.teams || [];
  const project = x => ({ ...x, statusType: x.status.type, status: { id: x.status.id || "s", name: x.status.name } });
  const tools = {
    ListIssues(a) {
      only(a, "view", "filter", "archiveMode", "limit", "skip", "orderBy", "select");
      if (a.view.type !== "All" || a.limit > 50) fail("view, limit");
      for (const k in a.filter) if (!holds[k]) fail("filter " + k);
      const all = db.issues.filter(i => !!i.archivedAt === (a.archiveMode === "trashed")).filter(i => Object.entries(a.filter).every(([k, v]) => holds[k](i, v)));
      const { page, some } = window(all, a, db.page);
      return { page, issues: some.map(i => pick("Issue", present(i), a.select)) };
    },
    RetrieveEntities({ entities, selectByType, ...rest }) {
      only(rest);
      if (!entities.length || entities.length > 10) fail("entities");
      // A pull request goes by its URL
      const all = { Issue: db.issues.map(present), User: db.users || [], PullRequest: Object.entries(db.pulls || {}).map(([url, ids]) =>
        ({ id: url, url, linkedIssues: ids.map(identifier => ({ type: "closes", issue: { id: "uuid-" + identifier, identifier } })) })),
        Project: (db.projects || []).map(project) };
      return { entities: entities.flatMap(e => all[e.type].filter(x => x.id === e.id || x.identifier === e.id)
        .map(x => pick(e.type, x, selectByType[e.type]))) };
    },
    QueryIssueActivity(a) {
      only(a, "issues", "include", "limit", "skip");
      if (a.issues.length > 10 || a.limit > 100) fail("issues, limit");
      const all = a.issues.map(({ id }) => {
        const { page, some } = window((db.history || {})[id] || [], a);
        return { issue: { identifier: id }, pagination: { total: page.totalCount, skip: page.offset, limit: a.limit, hasMore: page.hasMore }, timeline: some };
      });
      return all.length === 1 ? all[0] : { results: all };
    },
    QueryProjectActivity(a) {
      only(a, "projects", "include", "limit");
      if (a.limit > 100) fail("limit");
      return { project: a.projects[0], timeline: (db.history || {})["project:" + a.projects[0].id] || [] };
    },
    ListInboxNotifications(a) {
      only(a, "categories", "cutoffAt", "limit", "skip", "select");
      if (a.limit > 50) fail("limit");
      const all = (db.inbox || []).filter(n => a.categories.includes(n.category) && Date.parse(n.createdAt) >= Date.parse(a.cutoffAt));
      const { page, some } = window(all, a);
      return { page, notifications: some.map(n => pick("Notification", n, a.select)) };
    },
    GetCurrentUser: ({ select }) => ({ user: pick("User", { ...db.me, teams: (db.me.teams || []).map(t => ({ ...t, name: "Parent › " + t.name })) }, select) }),
    ListCycles: ({ team, selector }) => ({ cycles: selector.type === "active" && (db.cycles || {})[team.id] ? [{ id: db.cycles[team.id] }] : [] }),
    ListProjects({ filter, select }) {
      if (filter.members ? filter.members.$contains !== "current" : !filter.statusType.$is) fail("members, statusType");
      const { $is, $not = [] } = filter.statusType;
      return { projects: (db.projects || []).filter(x => $is ? x.status.type === $is : !x.others && !$not.includes(x.status.type))
        .map(x => pick("Project", project(x), select)) };
    },
    ListTeams: ({ query, select }) => ({ teams: teams.filter(t => t.name.toLowerCase().includes(query.toLowerCase())).map(t => pick("Team", t, select)) }),
    ListIssueLabels(a) {
      only(a, "view", "name", "limit", "skip", "select");
      if (a.limit > 50) fail("limit");
      const all = (db.labels || []).filter(l => !l.team || l.team === a.view.team.id).filter(l => !a.name || l.name.split(" › ").pop().toLowerCase() === a.name.toLowerCase());
      const { page, some } = window(all, { limit: 25, ...a }, db.page);
      return { page, labels: some.map(l => pick("Label", l, a.select)) };
    },
    ListProjectLabels(a) {
      only(a, "view", "limit", "skip", "select");
      if (a.view.type !== "Team" || a.limit > 50) fail("view, limit");
      const { page, some } = window(db.projectLabels || [], a, db.page);
      return { page, labels: some.map(l => pick("Label", l, a.select)) };
    },
    ListUsers(a) {
      only(a, "team", "query", "limit", "skip", "select");
      const all = (db.users || []).filter(u => (!a.team || u.team === a.team.id) && (!a.query || (u.name + (u.email || "")).toLowerCase().includes(a.query.toLowerCase())));
      const { page, some } = window(all, a, db.page);
      return { page, users: some.map(u => pick("User", u, a.select)) };
    },
    UpdateIssue(a) {
      only(a, "issue", "title", "description", "priority", "state", "assignee", "delegate", "project", "labels", "dueDate");
      if (a.dueDate && !a.dueDate.date) fail("dueDate");
      calls.push(["UpdateIssue", a]);
      return {};
    },
    CreateIssue(a) {
      only(a, "title", "description", "team", "state", "assignee", "delegate", "project", "priority", "dueDate", "labels");
      if (!a.title || !a.team.id || (a.dueDate && !a.dueDate.date)) fail("title, team, dueDate");
      calls.push(["CreateIssue", a]);
      return { id: "uuid-new", identifier: "INV-99" };
    },
    DeleteIssue(a) { only(a, "issue"); if (!/^uuid-/.test(a.issue.id)) fail("issue"); calls.push(["DeleteIssue", a]); return {}; },
    RestoreIssue(a) { only(a, "issue"); if (!/^uuid-/.test(a.issue.id)) fail("issue"); calls.push(["RestoreIssue", a]); return {}; },
    UpdateProject(a) {
      only(a, "project", "name", "content", "status", "priority", "lead", "labels");
      if (a.content && a.content.some(c => c.type !== "replace")) fail("content");
      calls.push(["UpdateProject", a]);
      return {};
    },
    CreateProjectUpdate(a) {
      only(a, "projectId", "health", "body");
      if (!["onTrack", "atRisk", "offTrack"].includes(a.health)) fail("health");
      calls.push(["CreateProjectUpdate", a]);
      return {};
    },
    UpdateProjectUpdate(a) { only(a, "id", "body", "health"); calls.push(["UpdateProjectUpdate", a]); return {}; },
    PostComment(a) { only(a, "target", "body"); calls.push(["PostComment", a]); return {}; },
    EditComment(a) { only(a, "comment", "body"); calls.push(["EditComment", a]); return {}; },
  };
  return new Proxy({}, {
    get: (_, name) => async args => {
      const tool = name.replace("linear_mcp_server_", "");
      if (!tools[tool] || (db.without || []).includes(tool)) throw new Error(`Tool "${name}" not found`);
      if ((db.down || []).includes(tool)) throw new Error(tool + " down");
      return [{ text: JSON.stringify(tools[tool](args)) }];
    },
  });
};

for await (const line of createInterface({ input: process.stdin })) {
  const { db, code } = JSON.parse(line);
  const calls = [];
  let out;
  try {
    const ok = await (new Function("codemode", "return (" + code + ")"))(linear(db, calls))();
    out = { ok: typeof ok === "string" ? ok : JSON.stringify(ok), calls };
  } catch (e) {
    out = { error: String(e) };
  }
  process.stdout.write(JSON.stringify(out) + "\n");
}
