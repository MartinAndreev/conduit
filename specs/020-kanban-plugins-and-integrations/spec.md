# 020 — Глобален Kanban Борд, Плъгин Платформа и Git / PM Интеграции

Дата: 2026-12-09.
Статус: **одобрена продуктова посока (Conduit v2 Master Blueprint); спецификация за имплементация по етапи**.

Надгражда: [014-daemon-and-api](../014-daemon-and-api/spec.md), [015-conduit-mcp-server](../015-conduit-mcp-server/spec.md), [017-threads-and-worktrees](../017-threads-and-worktrees/spec.md).

## Цел и обхват

Обединява на едно място **глобалния Kanban борд** за всички проекти, **единната 3-слойна плъгин платформа**, интеграциите с **GitHub и GitLab** (PR/MR мониторинг и действия с човешки Merge бутон) и официалните PM провайдъри (**Linear, Jira, ClickUp, GitHub Spec Kit**), така че потребителят да следи задачи, сторита, коментари и PR-и без да напуска Conduit.

## Приети решения

### 1. Глобален и Проектен Kanban Борд
- **Вграден Kanban по подразбиране:** всеки проект без външен PM тул използва вградения локален Kanban борд в Turso.
- **Глобален изглед за всички проекти:** с бутон/превключвател между **обединен изглед** и **групиран изглед по проект** (swimlanes).
- **Източник на истина при външен PM тул (Вариант А):**
  - Когато проектът е вързан към Linear / Jira / ClickUp / GitHub Spec Kit, външният инструмент е source of truth за сторитата и статусите им;
  - Всяка карта показва линк към външното стори, активния тред/ботове и PR/CI статуса;
  - Вътрешният TODO/handover state в Conduit следи оперативния прогрес на агентите под сторито, за да може друг агент да поеме спряна задача без да препрочита целия код.

### 2. Единна 3-слойна Плъгин Платформа (`plugin.json`)
- **Backend / Provider слой (out-of-process / MCP):**
  - Плъгините за Jira, Linear, ClickUp, GitHub Spec Kit, GitHub и GitLab работят в отделен процес (или увиват готов MCP сървър) по типизирани договори (`PMProvider`, `GitHostProvider`). Краш в плъгин не събаря daemon-а.
- **UI слой:**
  - Стандартизирани Conduit изгледи (*Story Viewer*, *Comment Thread*, *Kanban Cards*, *PR Panel*), захранени по общия договор на провайдъра (единна, консистентна естетика).
  - Опционални sandboxed UI панели (в стил MCP Apps) за специфични екрани на плъгин.
- **Editor слой:**
  - Декларативни LSP профили + CodeMirror 6 extensions (`spec 018`).

### 3. Официални PM Провайдъри (вкл. GitHub Spec Kit)
- **Linear, Jira, ClickUp (официални плъгини):**
  - Преглед на сторита/описания/статуси и оставяне на коментари директно от Conduit UI;
  - Излагане на контролирани MCP инструменти към `@assistant` (с 1-click Approve карта за външни промени/коментари).
- **GitHub Spec Kit като `PMProvider`:**
  - Чете локалните спекове и задачи от репото (`.specify/` / `specs/`) и ги показва в същия Story/Spec Viewer и на Kanban борда;
  - Ботовете отбелязват напредъка в `tasks.md` вътре в своя worktree като част от нормалния Git diff/PR.

### 4. GitHub и GitLab Интеграция (`GitHostProvider`)
- **Мониторинг per-thread:** отворен/draft/затворен/мърджнат статус на PR/MR, review коментари, CI pipeline статус и логове, merge конфликти.
- **Действия директно от Conduit (човек и ботове по права):**
  - създаване и обновяване на PR/MR (и Draft PR) от треда;
  - отговаряне на review коментари и 1-click препращане на избрани коментари като задачи към бот в чата;
  - четене на провален CI лог и изпращане към бот за анализ/поправка.
- **Твърдо правило за Merge:** нито един бот или автоматизация не може да мърджва — **Merge е винаги изричен бутон при потребителя**.

### 5. Автентикация и Сигурност
- Всички токени (GitHub, GitLab, Linear, Jira, ClickUp) се пазят в **OS Keychain** (macOS Keychain / Windows Credential Manager / Linux Secret Service).
- Където е налично, се поддържа преизползване на локално автентикирани `gh` / `glab` сесии.
- Токени никога не се записват в plain-text файлове, Turso или Git.

## Критерии за приемане

1. Глобален Kanban борд с работещ toggle „Обединен / По проект“ и директна навигация към тред, PR и стори.
2. Плъгин loader за `plugin.json` с процес изолация и contract тестове за `PMProvider` и `GitHostProvider`.
3. Първи референтни провайдъри: **GitHub** (PR/CI/comments + човешки Merge бутон), **Linear** (Story Viewer + comments + Kanban sync), **GitHub Spec Kit** (file-based viewer), последвани от **GitLab**, **Jira** и **ClickUp**.
4. Всички креденшъли минават през OS Keychain adapter с redaction тестове.

## Отворени технически решения преди имплементация

- Интервал и стратегия за polling vs webhooks/local refresh на PR/CI и PM статуси без изчерпване на API rate limits (особено при безплатни планове като ClickUp 100 MCP calls/day или GitHub API).
- Точен IPC транспорт между Go daemon и out-of-process плъгините (MCP stdio JSON-RPC).
