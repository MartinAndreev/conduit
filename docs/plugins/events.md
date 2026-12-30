# Events, and asking Conduit for something

A plugin with a process of its own hears what happens in Conduit and can ask Conduit to do something, also when no window
is open.

```json file=plugin.json
{
  "schema_version": 2,
  "id": "acme.watcher",
  "name": "Watcher",
  "version": "1.0.0",
  "min_conduit_version": "0.10.0",
  "execution": "trusted-process",
  "permissions": ["notifications.create", "messages.read"],
  "events": ["turn.completed", "ci.failed"],
  "backend": {
    "transport": "stdio_jsonrpc",
    "command": "node",
    "args": ["server.mjs"],
    "start": "on_demand"
  },
  "contributes": {}
}
```

```js file=server.mjs
import { createInterface } from "node:readline";

const waiting = new Map();
let lastId = 0;

const send = (message) => process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", ...message })}\n`);

/** Asks Conduit for something and waits for the answer. */
function conduit(method, params) {
  const id = `c${++lastId}`;
  send({ id, method, params });
  return new Promise((resolve, reject) => waiting.set(id, { resolve, reject }));
}

const methods = {
  "health.ping": () => ({ ok: true }),
  "events.handle": async (event) => {
    if (event.kind === "ci.failed") {
      await conduit("conduit.notify", { title: `CI failed for #${event.data.number}`, text: event.data.checks.join(", ") });
    }
    return {};
  },
};

for await (const line of createInterface({ input: process.stdin })) {
  const { id, method, params, result, error } = JSON.parse(line);
  if (method === undefined) {
    const { resolve, reject } = waiting.get(id) ?? {};
    waiting.delete(id);
    if (error) reject?.(Object.assign(new Error(error.message), { code: error.data?.code }));
    else resolve?.(result);
    continue;
  }
  if (id === undefined) continue;
  Promise.resolve()
    .then(() => {
      if (!Object.hasOwn(methods, method)) throw new Error(`unknown method ${method}`);
      return methods[method](params ?? {});
    })
    .then((answer) => send({ id, result: answer }))
    .catch((problem) => send({ id, error: { code: -32000, message: String(problem.message) } }));
}
```

Requests go both ways on the same pipe. The ids of the two sides are separate, so tell them apart by `method`: a message
with `method` is a question to you, one without it is an answer. Only `stdio_jsonrpc` has events and requests, not an MCP
server.

## When the process runs

| `backend.start` | |
|---|---|
| `always` (default) | from the start of Conduit until it ends. For a plugin that watches something itself, like a chat service |
| `on_demand` | starts for an event, a call from a panel or a tool, and stops after 5 minutes without work. For everything else |

An `on_demand` process loses its memory when it stops. Keep what has to stay in a file: `CONDUIT_PLUGIN_DATA` names a folder
that is only for your plugin and stays after an update.

## Events

Conduit calls `events.handle` with one event at a time, in order, and waits for the answer before the next. An answer has to
come within 60 seconds. After an error or that time a line is written in the log of the plugin, and the event does not come
again. The next one comes then, also when you still work on the last.

```json
{
  "id": "evt_01",
  "kind": "turn.completed",
  "time": "2026-12-30T10:00:00Z",
  "project": { "id": "prj_1", "name": "shop" },
  "thread": { "id": "thr_1", "title": "Fix the cart" },
  "data": { "conversation_id": "cnv_1", "bot_id": "dev", "status": "completed", "message_id": "msg_1", "text": "Done, the…" }
}
```

`project` and `thread` are missing when the event has none. Their `name` and `title` come only with the permission
`threads.read`, the ids always. Ignore fields and kinds that you do not know.

| Kind | When | `data` |
|---|---|---|
| `turn.started` | an agent starts to work | `conversation_id`, `bot_id`, `trigger_message_id` |
| `turn.completed` | it ended | the same, `status` (`completed`, `failed`, `canceled`), `message_id`, `text`\*, `error`\* |
| `message.created` | a message in a chat | `conversation_id`, `message_id`, `author_kind` (`human`, `bot`, `system`), `author_id`, `text`\* |
| `approval.requested` | an agent waits for the user | `approval_id`, `bot_id`, `tool`, `text`\* |
| `approval.resolved` | the user decided, or the time ran out | `approval_id`, `bot_id`, `tool`, `status` (`approved`, `dismissed`, `expired`) |
| `card.created`, `card.updated`, `card.moved` | the board | `card_id`, `key`, `status`, `version`, `title`\*\*, and `from_status` when it moved |
| `thread.created`, `thread.archived` | | |
| `pr.updated` | a pull request | `provider`, `number`, `action` |
| `ci.failed` | the checks of a pull request | `number`, `branch`, `checks` (names) |

\* Only with the permission `messages.read`, and up to 16 KB.
\*\* Only with the permission `cards.read`.

- `trigger_message_id` is the message that started the turn, and `message_id` the answer.
- A thread can have several chats, each with its own `conversation_id`.
- Nothing is kept for later. What happens while Conduit is closed or the plugin is off does not come. Ask for the state of
  now when your process starts.
- Up to 256 events wait. When more come, the oldest are dropped and the next event has `missed` with their number.
- While an `always` process starts, is updated or starts again after a crash, its events wait for up to 30 seconds. Those
  that come while it does not run at all are counted in `missed`, also when the user stopped it.
- A message that your own plugin wrote does not come back to it. Changes of cards do: compare the `version`, so that you do
  not answer yourself for ever.

## Requests

Send them like `conduit("conduit.notify", …)` above.

| Method | Parameters | Answer | Permission |
|---|---|---|---|
| `conduit.notify` | `title`, `text`, `level` (`info`, `warning`), `project_id`, `thread_id` | `{}` | `notifications.create` |
| `conduit.projects.list` | | `[{ id, name }]` | `threads.read` |
| `conduit.threads.list` | `project_id` | `[{ id, title, status }]` | `threads.read` |
| `conduit.bots.list` | `project_id` | `[{ id, name }]` | `threads.read` |
| `conduit.approvals.list` | | what waits now: `[{ approval_id, bot_id, tool, project, thread, text* }]` | `threads.read` |
| `conduit.messages.list` | `conversation_id`, `limit` (up to 100) | the last messages: `[{ message_id, author_kind, author_id, text, time }]` | `messages.read` |
| `conduit.messages.send` | `project_id`, `thread_id`, `text` | `{ conversation_id, message_id }`. No agent starts, also with `@name` in the text | `messages.send` |
| `conduit.cards.list` | `project_id`, `status` | `[{ card_id, key, title, description, status, labels, version }]` | `cards.read` |
| `conduit.cards.create` | `project_id`, `title`, `description`, `status`, `labels` | the card | `cards.write` |
| `conduit.cards.move` | `project_id`, `card_id`, `status` | the card, without `title`, `description` and `labels` when the plugin may not read cards | `cards.write` |
| `conduit.agents.run` | `project_id`, `thread_id`, `bot_id`, `prompt` | `{ conversation_id, message_id }` at once. The result comes as `turn.completed` with this `message_id` in `trigger_message_id` | `agents.run` |
| `conduit.panel.send` | `name`, `data` | `{}`. Every open panel of the plugin gets it, see below | |

- `text` and `prompt` may be up to 32 KB.
- A notification is shown only while the app is open. It is not kept.
- The text of `conduit.approvals.list` needs `messages.read` too.
- At most 16 requests may wait for an answer at once.
- A moved card goes to the end of its new column. When it comes from a tracker like Linear, it moves there too.
- A card that a plugin moves starts no automation of the user. Use `conduit.agents.run` to start an agent.

An error has a stable code in `error.data.code`:

| Code | Why |
|---|---|
| `permission_denied` | the manifest does not have the permission |
| `unknown_method`, `invalid_params`, `not_found` | the request |
| `rate_limited` | over 60 requests a minute, or over the limit for agents |
| `agents_paused` | the user stopped the agents of this plugin, or all automations |
| `failed` | it did not work; `message` says why |

### Starting agents

`conduit.agents.run` costs the user money, so it has its own limits:

- At most 10 starts an hour for one plugin. A start that fails counts too, and a restart does not begin a new hour.
- The user can stop it for your plugin in Settings, and for all with the pause of the automations. This and turning the
  plugin off also end the agents that it already started, waiting or working: their `status` is `canceled`.
- One start is one agent. Names in its answer call nobody else.
- The agent asks the user for everything that it would ask for in a chat. A plugin can never approve something.
- The prompt is shown in the chat as a quote of your plugin. An `@name` in it starts nobody else.
- When the agent works already, the start waits for its turn.
- Put text from outside in `prompt` only from people that the user chose. Everyone who writes there tells an agent on this
  computer what to do.

## Permissions

| Permission | The process may |
|---|---|
| `notifications.create` | show notifications |
| `threads.read` | see the names of projects, threads and agents, and what waits for approval |
| `messages.read` | read what the user and the agents write |
| `messages.send` | write in chats |
| `cards.read` | read the cards on the board |
| `cards.write` | create and move cards, also in the tracker that a card comes from |
| `agents.run` | start agents |

The user sees them, and the list of events, before the plugin is allowed. A new one in a later version is asked for again.

A process has all rights of the user, so this list is a promise and not a wall. Ask only for what you use.

## Data for an open panel

`conduit.panel.send` pushes something to the panels of your plugin that are open now:

```tsx
import { Text, useBackendEvent, useState } from "@conduit/plugin";

function Status() {
  const [status, setStatus] = useState("");
  useBackendEvent<string>("status", setStatus);
  return <Text>{status}</Text>;
}
```

In a panel with its own page: `conduit.onBackendEvent("status", (data) => …)`. `data` is JSON up to 64 KB, and
10 messages a second may be sent. A panel that opens later does not get what was sent before, and one that was away for a
moment may miss some. So send that something changed, and give the panel a method to ask for the state.
