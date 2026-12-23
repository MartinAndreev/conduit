# Frontend React & UI Architecture Rules

These rules govern all React components, hooks, and UI primitives under `internal/presentation/gui/frontend/`.

## 1. Strict separation of business logic and rendering
- Keep React components focused on **rendering, layout, and wiring callbacks**.
- Never embed complex state transitions, form state machines, filtering pipelines, or imperative `fetch` / `useEffect` data-loading chains inside `.tsx` view components.
- Move view state logic into dedicated custom hooks (`src/hooks/use*.ts` or co-located `use*.ts` next to the feature) and server data access into TanStack Query hooks (`src/hooks/queries/`).

## 2. Server state & fetching via TanStack React Query (`@tanstack/react-query`)
- Use `useQuery`, `useQueries`, and `useMutation` for all daemon HTTP reads and writes (never manual `useEffect` + `useState` fetch loops).
- Centralize query keys in a single typed key factory (`src/hooks/queries/keys.ts`).
- WebSocket push events (`DaemonEventStream`) invalidate the corresponding query keys via `queryClient.invalidateQueries` rather than duplicating imperative reload logic.
- Always wrap the app root (`main.tsx`) and Storybook preview (`.storybook/preview.tsx`) with `QueryClientProvider`.

## 3. Tabular data via TanStack Table (`@tanstack/react-table`) & `<DataTable />`
- Render all structured data tables (Linear/GitHub/Jira issues, automation runs, audit logs, etc.) through the shared shadcn/ui [`DataTable`](../../internal/presentation/gui/frontend/src/components/ui/data-table.tsx) primitive backed by `@tanstack/react-table`.
- Keep column definitions typed (`ColumnDef<TData, TValue>[]`) and separated from row rendering mechanics.

## 4. Custom Hook + `useReducer` threshold (`> 2–3 useState`)
- Whenever a component needs **more than 2–3 `useState` hooks** (or coordinates coupled UI/form state transitions), extract that state into a **custom hook powered by `useReducer`**.
- Define a pure, exported reducer function with typed discriminated-union `Action` types so state transitions are deterministic, readable, and directly unit-testable without rendering DOM.
- Keep simple isolated local toggles (1–2 independent flags or a single input string) lightweight; do not over-abstract trivial components.

## 5. Custom UI primitives & Storybook coverage
- Never render raw native `<select>` elements — always use the custom Radix-backed [`Select`](../../internal/presentation/gui/frontend/src/components/ui/select.tsx) primitive so triggers, chevrons, icons, and dark popovers remain consistent across macOS WebView and browsers.
- Every reusable UI primitive (including `<DataTable />` and `<Select />`) and Workbench view must have Storybook stories so the UI kit can be audited in isolation.
