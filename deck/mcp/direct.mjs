// The portal's codemode, here (see direct.go): a line in ({code}), the code
// run, its tools' calls a line out each ({id, tool, args}), answered by a line
// in ({id, content} or {id, error}), then a last one out ({ok} or {error})
import { createInterface } from "node:readline";

const waiting = new Map();
const say = x => process.stdout.write(JSON.stringify(x) + "\n");

const codemode = new Proxy({}, {
  get: (_, tool) => (args = {}) => new Promise((resolve, reject) => {
    const id = waiting.size + 1; // (never taken out: each its own)
    waiting.set(id, { resolve, reject });
    say({ id, tool, args });
  }),
});

const run = async code => {
  try {
    const ok = await (new Function("codemode", "return (" + code + ")"))(codemode)();
    say({ ok: typeof ok === "string" ? ok : JSON.stringify(ok) ?? "" });
  } catch (e) {
    say({ error: String(e) });
  }
};

for await (const line of createInterface({ input: process.stdin })) {
  const { code, id, content, error } = JSON.parse(line);
  if (code !== undefined) run(code);
  else if (error !== undefined) waiting.get(id).reject(new Error(error));
  else waiting.get(id).resolve(content);
}
