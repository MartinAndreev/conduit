# Договор: Go Headless Daemon, Single-Writer Lock и Unified HTTP/WS API (`CON-2`)

Дата: 2026-12-09.
Статус: одобрен договор за имплементация на [CON-2](https://linear.app/conduit-harness/issue/CON-2/go-headless-daemon-single-writer-lock-and-unified-httpws-api) към [spec.md](../spec.md).

---

## 1. Архитектурни граници и собственост на пакетите

| Пакет | Отговорност | Забранени зависимости |
| --- | --- | --- |
| `internal/daemon` | Domain value types (`InstanceID`, `State`, `RuntimeInfo`, `Envelope`, `ShutdownReport`, wire DTOs, типизирани грешки) | Без `net/http`, `os` I/O, SQL, `internal/app/*` |
| `internal/daemon/rules` | Чисти детерминистични policy правила (`DecideLifecycleTransition`, `DecideCursorReplay`, `DecideBearerAuth`, `DecideTicketAuth`, `DecideListenAddress`, `DecideShutdownOutcome`) | Без I/O, без mutex, без import на parent/infra пакети |
| `internal/daemoninfra/lock` | OS single-writer lock (`flock` на Unix / `LockFileEx` на Windows), stale socket cleanup след lock, атомарна публикация/почистване на `daemon.json` (`0600`) | Без HTTP/WS или application sequencing |
| `internal/daemon/eventbus` | Монотонен `uint64` cursor, bounded ring buffer, атомен replay→live handoff, nonblocking fan-out и backpressure | Без HTTP/WS или SQL |
| `internal/app/daemon` | Application lifecycle процедура (`Start`/`Run`/`Shutdown`), `ProcessRegistry` над `internal/process.CleanupOwner` и `startup.CleanupObserver`, координация на `startup.Service` и `projects.Service` | Без директни SQL връзки и без HTTP DTO |
| `internal/daemon/httpapi` | Тънък REST (`/api/v1/...`) и WebSocket (`/api/v1/events`) слой върху `net/http` и `github.com/coder/websocket`, Bearer + WS ticket auth | Без бизнес логика и без собствено състояние за проекти/startup |
| `internal/daemon/client` | Go клиент за discovery от `daemon.json`, HTTP заявки по UDS или loopback TCP, и WS subscription с cursor reconnect | Без server internals |
| `cmd/conduit` | Composition root: добавя `conduit daemon [--home PATH] [--listen ADDR] [--shutdown-timeout DURATION]` без да променя default TUI поведението без аргументи | Без Wails/desktop зависимости |

Всички синхронни mutex обхвати в новите пакети използват `internal/lockscope.WithMutexLock`.

---

## 2. Single-Writer Lock и Runtime Files (`~/.conduit`)

Директория на данните: `<home>/.conduit` (създава се с `0700` при липса, ако `<home>` е валиден абсолютен път).

| Файл | Права (Unix) | Собственост и семантика |
| --- | --- | --- |
| `daemon.lock` | `0600` | OS exclusive non-blocking lock (`flock` / `LockFileEx`). Държи се отворен през целия живот на daemon-а. При `SIGKILL`/crash ОС освобождава lock-а автоматично. |
| `daemon.sock` | `0600` | Unix domain socket (само на macOS/Linux). Почиства се **едва след** придобиване на `daemon.lock`, само ако `Lstat` докаже, че пътят е `fs.ModeSocket` (никога не изтрива обикновен файл, директория или symlink). |
| `daemon.json` | `0600` | Атомарно публикуван descriptor (частен temp файл в същата директория → write → `Sync` → `Close` → atomic rename + dir sync). Съдържа `instance_id`, `pid`, `started_at`, `unix_socket`, `http_url`, `auth_token`. Премахва се при чист shutdown само ако файлът все още принадлежи на текущия `instance_id`. |

Конкурентен старт:
- Ако `daemon.lock` вече е зает от друг процес, вторият `conduit daemon` отказва веднага с `daemon.ErrAlreadyRunning`, без да модифицира `daemon.sock`, `daemon.json` или локалните бази.

---

## 3. Жизнен цикъл и Bounded Process Cleanup

Състояния на daemon-а (`daemon.State`):
- `starting` → `running` → `draining` → `stopped` (и `starting` → `draining` / `stopped` при грешка при старт).
- Преходите се оценяват от `rules.DecideLifecycleTransition`. Повторен `Shutdown` е идемпотентен и връща същия краен `ShutdownReport`.

Последователност при graceful shutdown (с общ bounded `ShutdownTimeout`, default `5s`):
1. Преход `running` → `draining` (отказва нови мутиращи заявки с `503 Service Unavailable`).
2. Публикуване на `daemon.shutting_down` в event bus-а.
3. Bounded HTTP server shutdown (`http.Server.Shutdown`) + затваряне на активните WS клиенти с чист close frame (`StatusGoingAway`).
4. Bounded cleanup на всички регистрирани в `ProcessRegistry` `*process.CleanupOwner` и `startup.CleanupObserver` ресурси: извиква се `BeginCleanup()` за всеки и се чака `Await(shutdownCtx)`.
   - Ако някой observer не завърши в рамките на бюджета, `Shutdown` не блокира безкрайно; връща `ShutdownReport{Complete: false, PendingProcesses: N, Err: ...}` и запазва observer-ите достъпни.
5. Затваряне на отворените storage/listeners, премахване на `daemon.json` и `daemon.sock`, освобождаване и затваряне на `daemon.lock`.
6. Преход → `stopped`.

---

## 4. Монотонен Event Cursor и Reconnect протокол

### Envelope формат (JSON)

```json
{
  "cursor": 42,
  "instance_id": "daemon_01...",
  "event_id": "evt_01...",
  "kind": "approval.requested",
  "occurred_at": "2026-12-09T19:00:00Z",
  "payload_version": 1,
  "payload": {}
}
```

### Гаранции на `eventbus`
- `Cursor` е строго монотонен `uint64` (`1, 2, 3, ...`) за даден `instance_id`.
- `Publish` и `Subscribe` споделят един mutex critical section (`lockscope.WithMutexLock`).
- `Subscribe(ctx, SubscribeRequest{InstanceID, AfterCursor})` оценява `rules.DecideCursorReplay`:
  - `after == 0` и празен/съвпадащ `instance_id` → `StartLive` (клиентът получава `stream.hello`, `stream.replay_end`, после live събития).
  - `instance_id` съвпада (или е празен при `after > 0` в същата инстанция) и `after == head` → `StartLive`.
  - `after >= oldestAvailable - 1` и `after < head` → `ReplayEvents`: копира `(after, head]` и регистрира live канала в същия lock, така че нито едно събитие не се губи и не се дублира между replay и live.
  - `instance_id != "" && instance_id != currentInstanceID` → `ResyncRequired` (`reason: instance_changed`).
  - `after > head` → `ResyncRequired` (`reason: cursor_ahead_of_head`).
  - `after < oldestAvailable - 1` → `ResyncRequired` (`reason: cursor_expired`).
- Control messages (`cursor: 0`):
  - `stream.hello`: `{instance_id, head_cursor, oldest_cursor}`
  - `stream.replay_end`: `{instance_id, head_cursor}`
  - `stream.resync_required`: `{instance_id, head_cursor, oldest_cursor, reason}`
- Backpressure: всеки subscriber има bounded опашка (default `256`). При препълване publisher-ът не блокира; бавният subscriber се затваря с `ErrSlowConsumer` (WS close `StatusPolicyViolation` / reason `slow_consumer`), така че клиентът да reconnect-не с последния си обработен `cursor`.
- **Задължително условие за бъдещи контролни събития (`CON-7`):** при `stream.resync_required` (след ring-buffer overflow или рестарт на daemon-а) клиентът възстановява критичното състояние (напр. чакащи approval карти) чрез авторитетен HTTP snapshot endpoint, който `CON-7` трябва да изложи заедно с approval събитията.

---

## 5. Унифицирано HTTP + WebSocket API (`/api/v1`)

### Автентикация
- Всички `/api/v1/*` endpoints изискват `Authorization: Bearer <auth_token>` (constant-time сравнение чрез `crypto/subtle.ConstantTimeCompare`).
- `GET /api/v1/events` приема:
  - `Authorization: Bearer <auth_token>`, ИЛИ
  - `?ticket=<ticket_id>` издаден от `POST /api/v1/ws-tickets` (еднократен, `30s` TTL, bounded store).
- Невалиден/липсващ auth → `401 Unauthorized` с JSON error тяло (преди WS upgrade). Еднократният WS ticket се консумира атомарно при auth проверката на upgrade заявката (при последващ `503`/origin отказ клиентът изисква нов ticket).
- Стандартизирани error codes: `unauthorized` (`401`), `ticket_expired` (`401`), `ticket_used` (`401`), `invalid_request` (`400`), `invalid_cursor` (`400`), `invalid_application` (`400`), `unknown_project` (`404`), `startup_busy` (`409`), `ticket_capacity_reached` (`429`), `draining` (`503`).

### Error формат

```json
{
  "error": {
    "code": "unauthorized",
    "message": "valid bearer token required"
  }
}
```

### Endpoints

| Метод и път | Описание |
| --- | --- |
| `GET /api/v1/health` | Връща `{instance_id, pid, state, head_cursor, started_at, uptime_ms}`. |
| `GET /api/v1/startup` | Връща текущото състояние на startup операцията (`active`, `pending_cleanup`, `snapshot`). |
| `POST /api/v1/startup/initialize` | Стартира `startup.Service.Initialize` асинхронно (ако не е активен и няма pending cleanup; иначе `409 Conflict`). Публикува `startup.updated` събития в `eventbus`. |
| `POST /api/v1/startup/cancel` | Прекратява активната startup операция. |
| `GET /api/v1/projects` | Извиква `projects.Service.ReadCatalog`. |
| `POST /api/v1/projects` | `{path, base_dir}` → извиква `projects.Service.RegisterLocalProject` (`201 Created` при нова регистрация, `200 OK` иначе); само при нова регистрация публикува `projects.updated`. |
| `GET /api/v1/projects/last-opened?app=tui\|gui` | Извиква `projects.Service.RestoreLastProject`. |
| `POST /api/v1/projects/open` | `{app, project_id}` → извиква `projects.Service.RecordOpenedProject`; при промяна публикува `projects.updated`. |
| `POST /api/v1/ws-tickets` | Издава еднократен WS ticket `{ticket, expires_at}`. |
| `GET /api/v1/events` | WebSocket upgrade. Query params: `ticket` (опц.), `after` (`uint64`, default `0`), `instance_id` (опц.). |
| `POST /api/v1/shutdown` | Стартира graceful shutdown на daemon-а (отговаря `202 Accepted` преди затваряне на listeners). |

---

## 6. Извън обхвата на CON-2

- Разширена Turso проектна схема (TODO/handover, Notes, Verification, Telemetry) → `CON-3`
- Conduit MCP server и `conduit mcp-bridge` → `CON-4`
- Bot profiles, Group Chat, `@assistant` и durable approval execution → `CON-5` / `CON-6` / `CON-7`
- Wails React SPA (`CON-9`) и TUI миграция към daemon API (`CON-21`)
- Tailscale remote listener и PWA (`CON-22`)
