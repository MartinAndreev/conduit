# 015 — Conduit MCP Server и Sandbox-Safe Harness Bridge

Дата: 2026-12-09.
Статус: **одобрена продуктова посока (Conduit v2 Master Blueprint); спецификация за имплементация по етапи**.

Надгражда: [001-harness-storage](../001-harness-storage/harnesses.md), [007-claude-harness](../007-claude-harness/spec.md), [008-acp-harnesses](../008-acp-harnesses/spec.md), [012-project-memory](../012-project-memory/spec.md), [013-antigravity-harness](../013-antigravity-harness/spec.md), [014-daemon-and-api](../014-daemon-and-api/spec.md).

## Цел и обхват

Conduit Go daemon-ът излага **вътрешен, capability-scoped MCP сървър** към всеки стартиран харнес (Claude Code, Codex, OpenCode, Antigravity ACP и бъдещи), така че агентите да взаимодействат с Conduit през един типизиран, одитиран протокол вместо парсване на крехки текстови блокове и без да нарушават sandbox-а или `protected_paths`.

## Приети решения

1. **Един универсален протокол за всички харнеси:**
   - Инструментите се излагат по стандартния MCP протокол, за да работят еднакво за всеки бот независимо от избрания харнес/модел.
2. **Sandbox-safe транспорт (`conduit mcp-bridge`):**
   - Тъй като харнесите се пускат в строги sandbox профили (напр. macOS `sandbox-exec`, `network=off`, `agy acp --sandbox`) и нямат директен достъп до `~/.conduit`, Conduit конфигурира за всяка сесия лек **stdio MCP shim** (`conduit mcp-bridge --socket ... --token-env ...`).
   - Shim-ът препраща MCP JSON-RPC по **per-session Unix domain socket** (0600 права) / Windows Named Pipe към Go daemon-а.
3. **Capability-scoped достъп и ефемерен session token:**
   - Всеки стартиран turn/session получава уникален ефемерен токен, обвързан с `(bot_id, project_id, thread_id, worktree_id, session_id, turn_id, allowed_capabilities)`.
   - Политиката се оценява от чисто правило в daemon-а (напр. `DecideMCPCall`) преди всяко действие:
     - бот в Проект А не може да чете или пише в Проект Б;
     - `@reviewer` получава само read/comment/propose инструменти;
     - `@coder` получава todo/memory/ask-bot/terminal инструменти;
     - `@assistant` получава orchestrate/schedule/notes/PM/PR инструменти (с approval gate за външни ефекти);
     - **Merge на PR не се излага като MCP инструмент на никой бот** (винаги остава човешки бутон в UI).
   - Токенът се ревоква мигновено при `CloseSession` или `Cancel` (плюс твърд time ceiling).
4. **Без дублиране на чат отговори:**
   - Обикновеният финален текстов отговор на бота се публикува в текущия чат/DM като съобщение.
   - MCP инструментите се използват за **структурирани странични действия** и lazy loading на контекст:
     - Памет и бележки: `conduit_search_memory`, `conduit_propose_memory`, `conduit_update_bot_memory`, `conduit_notes_read`, `conduit_notes_write`;
     - Прогрес и контекст: `conduit_read_todo`, `conduit_update_todo`, `conduit_get_thread_context`, `conduit_record_verification`;
     - Колаборация: `conduit_ask_bot`, `conduit_post_dm`, `conduit_request_approval`;
     - Скилове и профил (в Global Home Chat): `conduit_update_soul`, `conduit_update_skill`;
     - Инструменти и интеграции (по права): `conduit_terminal_run`, `conduit_terminal_read`, `conduit_browser_*`, `conduit_pr_*` (без merge), `conduit_pm_*`, `conduit_schedule_*`.

## Сигурност и граници на отказ

- Socket файлът се създава с права `0600` и задължително се премахва при спиране/срив на сесията (и при старт на daemon-а се почистват stale socket файлове).
- Всеки MCP tool call се записва в event journal на треда (видим сгънат в чата) с redaction на аргументите и резултатите.
- Опит за неразрешен инструмент връща типизирана MCP грешка (`capability_denied` / `session_revoked`) без да спира daemon-а.
- Външни странични ефекти, маркирани с approval policy (напр. коментар в Linear/Jira/PR от `@assistant`), не се изпълняват директно — създават **1-click Approve карта** в чата и връщат статус `pending_approval`.

## Критерии за приемане

1. Тестове за изолация: токен от Проект А или ревокната сесия се отказват детерминистично.
2. Live/fixture тест на `conduit mcp-bridge` през stdio → Unix socket под macOS `sandbox-exec` (`network=off`).
3. Покритие на pure policy правилото за capability gate и approval gating за всички роли (`@architect`, `@coder`, `@reviewer`, `@assistant`).
4. Автоматичен cleanup на socket файловете при нормално затваряне, cancellation и timeout.

## Отворени технически решения преди имплементация

- Точният механизъм за инжектиране на MCP конфигурация във всеки от 5-те поддържани харнеса (флаг, временен config файл или ACP MCP handoff) без да се променя потребителският глобален конфиг на харнеса.
- Windows Named Pipe сигурност (DACL само за текущия потребител).
