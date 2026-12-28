# 021 — Автоматизация, Scheduled Tasks и Remote Достъп (Tailscale)

Дата: 2026-12-09.
Статус: **одобрена продуктова посока (Conduit v2 Master Blueprint); спецификация за имплементация по етапи**.

Надгражда: [014-daemon-and-api](../014-daemon-and-api/spec.md), [016-bots-and-group-chat](../016-bots-and-group-chat/spec.md), [017-threads-and-worktrees](../017-threads-and-worktrees/spec.md), [020-kanban-plugins-and-integrations](../020-kanban-plugins-and-integrations/spec.md).

## Цел и обхват

Осигурява локален **scheduler** (глобални и проектни задачи по календар/интервал), **елементарна event-driven автоматизация** с твърди предпазители срещу цикли, и **отдалечен достъп през Tailscale** към работещия Go daemon от телефон/браузър (PWA), с архитектурна подготовка за бъдещ multi-machine режим.

## Приети решения

### 1. Scheduled Tasks (глобални и по проект)
- **Поддържани графици:**
  - еднократна конкретна дата и час;
  - повтарящи се по интервал или календар (всеки ден, седмица, месец, година, стандартен cron израз).
- **Два безопасни режима на изпълнение:**
  1. **Read-only / Digest:** пуска се в отделен Automation тред (или избран тред), събира информация (напр. отворени PR-и, CI статус, memory audit) и изпраща резюме + нотификация.
  2. **Action / Worktree:** автоматично създава **нов изолиран worktree**, прави промените и пуска проверките, и спира на **Draft PR / чака човешко ревю**. Никога не пипа активни потребителски worktree-та и никога не мърджва.
- **Поведение при заспала машина:** per-task настройка `skip` (пропуска изпуснати чести проверки) или `run-on-wake` (изпълнява пропуснат дневен/седмичен отчет при събуждане, най-много веднъж).

### 2. Event-Driven Автоматизация (v1 тригери)
- Базов набор от събития:
  - `on_task_completed` (напр. след `@coder` автоматично стартира `@reviewer` или `@tester`);
  - `on_ci_failed` (уведомява треда и опционално пуска бот за анализ на CI лога);
  - `on_pr_comment` (препраща нови review коментари в треда);
  - `on_board_column_changed` (напр. преместване на карта в `In Progress` създава worktree и стартира назначен бот);
  - `on_schedule` (всички календарни/cron задачи).
- **Предпазители:**
  - Всяко правило има ясен `on/off` toggle и глобален **Pause All Automations** превключвател;
  - **Loop guard и cooldown** (напр. макс N задействания на PR/commit/час), така че автоматизациите да не могат да влизат в безкрайни вериги;
  - Автоматизациите, дефинирани в `.conduit/` на клонирано репо, остават изключени до изрично trust одобрение.

### 3. Отдалечен достъп (Tailscale PWA → Future Multi-Machine)
- **Етап 1 (v1 Tailscale Ready — без собствен cloud сървър):**
  - Go daemon-ът по подразбиране слуша само локално (`Unix socket` / `127.0.0.1`).
  - При изрично включване от потребителя слуша и на **Tailscale интерфейса**, като проверява Tailscale identity / device token и сервира същия React SPA като mobile-friendly PWA.
  - От телефона потребителят може да следи активни тредове, да пише в груповия чат / DM / `@assistant`, да одобрява 1-click Approve карти, да паузира ботове и да мърджва PR.
- **Етап 2 (по-късно, извън v1):**
  - Multi-machine / акаунт — свързване и превключване между няколко Conduit daemon инстанции на различни машини (през Tailscale mesh или собствен relay/registry).

## Сигурност и граници на отказ

- Всеки schedule run записва `run_id`, `started_at`, `finished_at`, `status`, изразходвани токени и причина при провал/пропускане в Turso.
- Пропуск или краш в една автоматизация не блокира scheduler-а за останалите задачи.
- Tailscale listener-ът не се включва автоматично; изключването му веднага прекратява отдалечените сесии.

## Критерии за приемане

1. Pure scheduler & trigger правила (`DecideScheduleDue`, `DecideMissedRunPolicy`, `DecideAutomationLoopGuard`) с детерминистични тестове (вкл. смяна на часови зони, високосни години и sleep/wake).
2. End-to-end тест на Read-only Digest и Action/Worktree schedule (доказва, че активният worktree остава недокоснат).
3. End-to-end тест на event trigger (`on_task_completed` → втори бот) с loop guard при повторен тригер.
4. Отваряне на React PWA от мобилен браузър през Tailscale с валиден auth и отказ без auth.

## Отворени технически решения преди имплементация

- Дали Tailscale интеграцията да използва вградения `tsnet` пакет в Go (нулев ръчен TLS/reverse-proxy setup, автоматичен HTTPS сертификат в tailnet) или bind към системния `tailscale0` интерфейс.
- Push нотификации към телефон при чакаща Approval карта (Web Push / Tailscale-compatible webhook / ntfy).
