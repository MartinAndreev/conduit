# 018 — Workbench UI, IDE-lite Editor (LSP), Споделен Терминал, Notes и TUI

Дата: 2026-12-09.
Статус: **одобрена продуктова посока (Conduit v2 Master Blueprint); спецификация за имплементация по етапи**.
Заменя: [004-project-navigation](../004-project-navigation/spec.md) (наследява визуалната посока за спокойна shadcn естетика със сдържан акцент, но преминава към React SPA в Wails + Orca-вдъхновен компактен layout).

Надгражда: [005-application-startup](../005-application-startup/spec.md), [006-project-catalog](../006-project-catalog/spec.md), [014-daemon-and-api](../014-daemon-and-api/spec.md).

## Цел и обхват

Основната повърхност на Conduit v2 е **Desktop GUI (Wails + React + TypeScript + shadcn/ui)**, която събира на едно място проекти/тредове, multi-agent чат, файлов браузър и live промени, лек кодов редактор с LSP, споделени терминали с табове и Markdown бележки — без да се налага потребителят да напуска приложението за преглед и редакции. Същият React SPA се сервира и за бъдещия Tailscale PWA клиент. **Олекотен TUI** остава поддържан като лек терминален клиент към същия Go daemon.

## Приети решения

### 1. Компактен 4-зонен Layout (итерация върху Orca)
- **Тънък Activity Rail (~44px икони):** Workspace, Notifications/Approvals, Kanban Board, Automations/Schedules; отдолу: Tailscale/Remote и Settings (без дублираща се икона за Bots).
- **Свиваем Left Sidebar (~260px):**
  - Search поле горе;
  - Секция **Bots** (аватари, последно съобщение, unread badge; клик отваря **Global Bot Home Chat (DM)** + таб за `Soul/Memory/Skills`; `+` за създаване/управление на ботове и групи);
  - Секция **Projects** с вложени тредове, child worktrees (`└`), host badge (`local` / remote), harness икона и PR статус;
  - **Footer Harness Quota Bar** (компактно показване на използваната квота/лимити по харнес).
- **Просторна централна зона с табове и Split View:**
  - Табове за `Group Chat` (+ `Thread Private DM`), `Editor & Diff`, `Browser (Playwright)`, `Terminal` с бутон **Split** (напр. Chat + Editor или Chat + Browser един до друг).
- **Свиваем десен Inspector панел (иконна лента горе):**
  - `Files` (дърво на активния worktree), `Changes` (live modified файлове и diff summary), `TODO & Memory` (локален handover TODO + Project Memory записи), `Notes`, `PR & Story`.

### 2. Лек редактор за код (IDE-lite) + LSP + Editor Plugins
- **Цел:** бърз преглед и редакции на различни езици в Conduit, не пълна замяна на тежко IDE с дебагер.
- **Функционалност:**
  - **CodeMirror 6** с syntax highlighting, търсене във файлове (ripgrep/daemon search), live diff режим (inline / side-by-side);
  - **LSP bridge в Go daemon-а** (JSON-RPC прокси към локално инсталирани езикови сървъри като `gopls`, `typescript-language-server`, `pyright`): ранно хващане на компилационни грешки и предупреждения (diagnostics), базов autocomplete, go-to-definition и проследяване на импорти;
  - **Разширяемост чрез плъгини:** декларативни LSP профили (добавяне на нов език с команда + grammar) и CodeMirror 6 extensions.

### 3. Споделен терминал с табове (per-worktree)
- Интегриран **xterm.js** върху реален PTY в Go daemon-а.
- Поддържа **множество табове (`+` / `✕`)**, автоматично закачени в директорията на избрания worktree (`integration` или `child worktree` — напр. отделен таб за `dev-server` и отделен за тестове).
- **Споделен режим (в стил Orca):** ботовете (по права през Conduit MCP) могат да четат изхода и да стартират команди в споделен терминал, докато потребителят вижда на живо изхода и може да прекъсва или пише.

### 4. Markdown бележки (Notes)
- Вграден Markdown редактор (с live preview) за проектни и тред-специфични бележки.
- Бележките се съхраняват в **локалната Turso база** на проекта (с cross-links към тредове/файлове) и са достъпни за ботовете през Conduit MCP.

### 5. Олекотен TUI
- Остава поддържан като тънък клиент към Go daemon-а за преглед на проекти/тредове, чат с ботове, одобрения (Approve карти) и преглед на TODO/статуси — без да дублира тежкия code editor или Playwright браузъра.

## Критерии за приемане

1. React SPA вътре в Wails се свързва с Go daemon по HTTP+WS без бизнес логика във фронтенда.
2. Отваряне, редактиране, запазване и live diff преглед на файлове в активния worktree + работещи diagnostics/autocomplete от поне един реален LSP (`gopls`).
3. Създаване и затваряне на множество терминал табове в различни worktrees с чист PTY cleanup при затваряне/спиране.
4. Създаване, редакция и MCP четене/запис на Markdown бележки в Turso.
5. Олекотеният TUI показва същото състояние на тредовете и чатовете от daemon-а.

## Отворени технически решения преди имплементация

- Дали да останем на Wails v2.15 или да оценим Wails v3 при миграцията към React + Vite build pipeline.
- Детайли на PTY библиотеката за Windows (ConPTY) спрямо macOS/Linux (`creack/pty`).
