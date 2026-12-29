// One JSON object per line comes in on stdin, one goes out on stdout.
// Write logs with console.error: Conduit shows them in Settings and in
// `conduit plugin logs __PLUGIN_ID__`.
import os from "node:os";
import { createInterface } from "node:readline";

const methods = {
  "health.ping": () => ({ ok: true }),
  // Each method that a panel calls has to be in backend.methods in plugin.json.
  "system.info": () => ({ host: os.hostname(), system: os.type(), uptime: Math.round(os.uptime()) }),
};

for await (const line of createInterface({ input: process.stdin })) {
  if (!line.trim()) continue;
  const request = JSON.parse(line);
  // A message without an id, like $/cancel, wants no answer.
  if (request.id === undefined) continue;
  void answer(request);
}

async function answer({ id, method, params }) {
  const reply = { jsonrpc: "2.0", id };
  try {
    if (!Object.hasOwn(methods, method)) {
      reply.error = { code: -32601, message: `unknown method ${method}` };
    } else {
      reply.result = await methods[method](params ?? {});
    }
  } catch (error) {
    console.error(error);
    reply.error = { code: -32000, message: String(error?.message ?? error) };
  }
  process.stdout.write(`${JSON.stringify(reply)}\n`);
}
