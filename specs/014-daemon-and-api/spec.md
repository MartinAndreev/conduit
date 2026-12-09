# 014 — Go Headless Daemon, Unified API и проектна база

Дата: 2026-12-09.
Статус: **одобрена продуктова посока (Conduit v2 Master Blueprint); спецификация за имплементация по етапи**. Този документ определя продуктовите и архитектурните граници; конкретните Go имена на пакети и SQL миграции се финализират при съответния implementation slice.

Надгражда: [001-harness-storage](../001-harness-storage/storage.md), [005-application-startup](../005-application-startup/spec.md), [006-project-catalog](../006-project-catalog/spec.md), [012-project-memory](../012-project-memory/spec.md).

## Цел и обхват

Всички повърхности на Conduit — **Desktop GUI (Wails + React SPA)**, **олекотен TUI**, **CLI** и бъдещият **Tailscale Web/PWA клиент** — работят като клиенти към един локален **Go headless daemon**.

Това позволява:
- фонова работа на ботове, групови чатове и event/cron автоматизации дори при затворен GUI прозорец;
- един източник на истина (single writer) към локалната Turso база и процесите;
- бъдещ remote достъп от телефон/браузър през Tailscale без пренаписване на ядрото и без задължителен собствен cloud сървър.

## Приети решения

1. **Daemon като единен собственик на състоянието:**
   - Всички бизнес процедури, harness процеси, worktree операции, MCP сесии, schedules и плъгини живеят в Go daemon процеса.
   - Клиентите (Wails GUI, TUI, PWA) само изпращат команди и се абонират за типизирани събития.
2. **Единно транспортно API (HTTP + WebSocket):**
   - Локално по подразбиране: **Unix domain socket** (macOS/Linux) / **Named pipe** (Windows) или loopback `127.0.0.1` с per-instance локален bearer токен.
   - Опционален **Tailscale listener** (изключен по подразбиране): при изрично включване от потребителя слуша на Tailscale интерфейса с Tailscale identity / device token автентикация и сервира същия React SPA като mobile-friendly PWA.
   - **Етап 2 (извън v1):** Multi-machine federation / акаунт между няколко Conduit daemon инстанции.
3. **Разширена локална база на проекта (Turso):**
   - Целият SQL и достъп до драйвера остава изолиран в `internal/storage/turso` (според `architecture.md`).
   - В допълнение към съществуващите сесии, event journal и Project Memory (`spec 012`), базата пази:
     - **Вътрешен TODO списък и handover checkpoint-и** per thread/task (какво е свършено, текущ state, следваща стъпка — за безболезнено поемане от друг агент без препрочитане на целия код);
     - **Markdown бележки (Notes)** на проекта (със свободен достъп за четене/запис от ботове през Conduit MCP);
     - **Verification & Evidence log** (преминали/провалени build, test, lint и Playwright проверки по commit/worktree);
     - **Decision & Artifact ledger** (приети/отхвърлени решения и линкове към планове/дифове/скрийншоти);
     - **Usage, Token & Loop telemetry** (разход, време, брой хопове и грешки по бот/тред/модел + агрегирана квота за footer лентата);
     - **Worktree / Branch / PR / CI кеш** и **Cross-links** (Kanban карта ↔ Thread ↔ Worktrees ↔ Notes ↔ PR ↔ външно стори);
     - **Project Guardrails & Recipes** (команди за build/test, защитени пътища, approval политики).

## Договори и инварианти

- **Single-writer lock:** Само една инстанция на daemon-а може да притежава data directory (`~/.conduit`); повторно стартиране се закача към активния daemon или връща ясна грешка.
- **Event stream & Reconnect:** WebSocket потокът използва монотонен sequence cursor, така че UI/TUI/PWA при reconnect възстановяват пропуснатите събития без загуба на контролни съобщения (напр. чакащи approval карти).
- **Graceful shutdown & Bounded cleanup:** При спиране daemon-ът прилага bounded cleanup върху притежаваните процеси (харнеси, терминали, LSP сървъри, Playwright, плъгини) без изоставени zombie процеси.
- **Непроменена граница за данни:** Паметта, бележките и телеметрията минават през redaction преди запис; тайните креденшъли живеят само в OS Keychain, не в Turso или YAML.

## Критерии за приемане

1. Стартиране, healthcheck, graceful shutdown и single-instance защита на Go daemon-а.
2. Wails React UI и олекотен TUI се свързват към един и същ работещ daemon и получават live събития едновременно.
3. Адитивна Turso миграция за новите таблици (TODO/handover, Notes, Verification log, Telemetry, Cross-links) с round-trip и crash-recovery тестове.
4. Опционален Tailscale/PWA endpoint е недостъпен без изрично включване и валиден auth токен.

## Отворени технически решения преди имплементация

- Точна схема на версиониране на HTTP/WS протокола (JSON-RPC vs REST + typed WS envelopes).
- Механизъм за авто-стартиране на daemon-а при отваряне на Wails Desktop app (embedded lifecycle vs OS user service `launchd`/`systemd`).
