// A fake portal: a line in ({db, code}), the code run on that Linear, a line
// out ({ok} or {error})
import { createInterface } from "node:readline";

const linear = db => {
  const say = x => [{ text: JSON.stringify(x) }];
  const page = (all, { limit = 50, cursor }) => {
    const from = Number(cursor || 0), to = from + Math.min(limit, db.page || limit);
    return { some: all.slice(from, to), hasNextPage: to < all.length, cursor: String(to) };
  };
  const tools = {
    list_issues(a) {
      const all = db.issues.filter(i =>
        (!a.assignee || i.assigneeId === db.me.id) && (!a.state || i.statusType === a.state) &&
        (!a.parentId || i.parentId === a.parentId) && (!a.team || i.teamId === a.team) &&
        (!a.project || i.projectId === a.project) && (!a.query || i.id === a.query));
      const { some, ...rest } = page(all, a);
      // Those fields alone, as Linear does
      return { issues: some.map(i => Object.fromEntries(["id", ...a.fields].map(f => [f, i[f]]))), ...rest };
    },
    get_issue({ id }) {
      const i = db.issues.find(i => i.id === id);
      if (!i) throw new Error("no issue " + id);
      const { cycleId, estimate, delegate, ...told } = i;
      return told;
    },
    list_comments: ({ issueId }) => ({ comments: (db.comments || {})[issueId] || [] }),
    get_user: () => db.me,
    list_cycles: ({ teamId }) => (db.cycles || {})[teamId] ? [{ id: db.cycles[teamId] }] : [],
    list_projects: () => ({ projects: db.projects || [] }),
  };
  return new Proxy({}, {
    get: (_, name) => async args => {
      const tool = name.replace("linear_mcp_server_", "");
      if ((db.down || []).includes(tool)) throw new Error(tool + " down");
      return say(tools[tool](args));
    },
  });
};

const p = x => Array.isArray(x) ? JSON.parse(x[0].text) : (typeof x === "string" ? JSON.parse(x) : x);

for await (const line of createInterface({ input: process.stdin })) {
  const { db, code } = JSON.parse(line);
  let out;
  try {
    out = { ok: JSON.stringify(await (new Function("codemode", "p", "return (" + code + ")"))(linear(db), p)()) };
  } catch (e) {
    out = { error: String(e) };
  }
  process.stdout.write(JSON.stringify(out) + "\n");
}
