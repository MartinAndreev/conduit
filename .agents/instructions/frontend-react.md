# Frontend React & UI Architecture Rules

These rules govern all React components, hooks, API clients, and UI primitives under `internal/presentation/gui/frontend/src/`.

## 1. DDD Feature-Sliced Directory Layout (`app → features → shared`)
Organize the frontend by **DDD bounded contexts** mirroring the Go daemon domains (`bots`, `chat`, `terminal`, `editor`, `inspector`, `usage`, `settings`, `notifications`, `tasks`, `automations`, `skills`, `artifacts`, `workbench`):

```text
src/
├── app/                      # Composition root (App.tsx, providers.tsx, main.tsx)
├── shared/                   # Domain-agnostic infrastructure & UI kit
│   ├── api/                  # HTTP transport (DaemonTransport), WS stream, bootstrap, shared types
│   ├── ui/                   # Pure shadcn/ui primitives + ui-kit.stories.tsx
│   ├── lib/                  # utils.ts, i18n.ts, highlight.ts, query-client.ts
│   └── test/                 # setup.ts, mock-data.ts
└── features/<domain>/        # Self-contained bounded-context feature slice
    ├── model/                # Pure domain DTOs, pure reducers & unit tests (zero React/IO)
    ├── api/                  # CQRS reads (queries.ts) & writes (commands.ts) + TanStack Query hooks
    ├── hooks/                # View-state orchestration hooks (use*.ts, zero JSX)
    ├── components/           # Pure rendering components + colocated *.stories.tsx & *.test.tsx
    └── index.ts              # Public barrel — the ONLY entry point other modules may import
```

- **Strict dependency direction:** `app → features → shared`. `shared/` must never import from `features/` or `app/`.
- **Public barrels only:** Cross-feature imports must go strictly through `@/features/<domain>` (`index.ts`), never reaching into another feature's internal `components/`, `hooks/`, or `api/` paths.

## 2. Strict separation of business logic and rendering
- Keep React `.tsx` components focused on **rendering, layout, and wiring callbacks**.
- Never embed complex state transitions, form state machines, filtering pipelines, or imperative `fetch` / `useEffect` data-loading chains inside `.tsx` view components.
- Put pure state transitions and domain DTOs in `model/`, view orchestration in `hooks/`, and server I/O in `api/`.

## 3. CQRS Server State via TanStack React Query (`@tanstack/react-query`)
- Separate each feature's daemon access into **`api/queries.ts`** (read endpoints, typed query keys, `useQuery` hooks) and **`api/commands.ts`** (mutating endpoints, `useMutation` hooks), all sharing the lightweight `shared/api/http.ts` transport.
- WebSocket push events (`DaemonEventStream` / Wails bridge) invalidate the corresponding query keys via `queryClient.invalidateQueries` rather than duplicating imperative reload logic.
- Always wrap `app/main.tsx` and `.storybook/preview.tsx` with `QueryClientProvider`.

## 4. Tabular data via TanStack Table (`@tanstack/react-table`) & `<DataTable />`
- Render all structured data tables (Linear/GitHub/Jira issues, automation runs, audit logs, etc.) through the shared shadcn/ui [`DataTable`](../../internal/presentation/gui/frontend/src/shared/ui/data-table.tsx) primitive backed by `@tanstack/react-table`.
- A table that can get long needs `virtual`, a height and a `size` for each column. Selection needs `getRowId`. Rows with `onRowClick` open with Enter by themselves; do not add your own key handling.
- Keep column definitions typed (`ColumnDef<TData, TValue>[]`) and separated from row rendering mechanics.

## 5. Custom Hook + `useReducer` threshold (`> 2–3 useState`)
- Whenever a component needs **more than 2–3 `useState` hooks** (or coordinates coupled UI/form state transitions), extract that state into a **custom hook powered by `useReducer`**.
- Define a pure, exported reducer function in `model/` (or the hook module) with typed discriminated-union `Action` types so state transitions are deterministic and unit-testable without rendering DOM.
- Keep simple isolated local toggles (1–2 independent flags or a single input string) lightweight; do not over-abstract trivial components.

## 6. Custom UI primitives & Storybook coverage
- Never render raw native `<select>` elements — always use the custom Radix-backed [`Select`](../../internal/presentation/gui/frontend/src/shared/ui/select.tsx) or [`SearchableSelect`](../../internal/presentation/gui/frontend/src/shared/ui/searchable-select.tsx) primitives so triggers, chevrons, icons, and dark popovers remain consistent across macOS WebView and browsers.
- Never hand-build an overlay (`fixed inset-0`, `role="dialog"`, `role="menu"`) — use `Dialog`, `ConfirmDialog`, `Popover`, `DropdownMenu` or `ContextMenu` from `shared/ui/`. They handle Escape, the focus trap, giving focus back and layering. For a panel beside a view that must stay usable, use `<Dialog modal={false}>` with `SidePanelContent`.
- Never hand-build the small pieces either. A label with its control goes in `Field` (it ties the label, hint and error to the control by itself); choices are `Checkbox`, `Switch` or `RadioGroup`, never a styled `<button>`; loading is `Spinner` or `LoadingState`; nothing to show is `EmptyState`; an error, warning or notice is `Callout`; a framed block is `Card`.
- For data use `Tree` (arrows, loading on open), `KeyValue` (the fields of one record), `Split` or `SplitHandle` (a border that moves by mouse and arrows) and `CodeEditor` (code that is not a file). Files keep `CodeMirrorEditor` from the editor feature.
- Every reusable UI primitive in `shared/ui/` and every feature view in `features/*/components/` must have colocated Storybook stories (`*.stories.tsx`) grouped cleanly by domain (`UI Kit / ...`, `Features / <Domain> / ...`).
