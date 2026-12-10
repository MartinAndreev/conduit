# Проверочни сценарии — `CON-2` (Go Headless Daemon & Unified HTTP/WS API)

Сценарии към [contracts/daemon-api.md](contracts/daemon-api.md). Всички тестове използват временни директории (`t.TempDir()`) и fake/изолирани ресурси — никога реалния `~/.conduit` на потребителя.

## 1. Чисти правила (`internal/daemon/rules`)
- `DecideLifecycleTransition`: позволени преходи (`starting→running`, `running→draining`, `draining→stopped`, `starting→draining`), идемпотентен повторен shutdown, отказ на невалидни преходи (напр. `stopped→running`).
- `DecideCursorReplay`: `after=0` → `StartLive`; `after==head` → `StartLive`; `oldest-1 <= after < head` → `ReplayEvents`; `after < oldest-1` → `ResyncRequired` (`cursor_expired`); `after > head` → `ResyncRequired` (`cursor_ahead_of_head`); сменен `instance_id` → `ResyncRequired` (`instance_changed`).
- `DecideAuth`: валиден Bearer, липсващ header, грешна схема, невалиден токен, валиден single-use WS ticket, вече използван ticket, изтекъл ticket.
- `DecideShutdownOutcome`: нула неизяснени процеси и нула грешки → `ShutdownClean`; оставащи pending observers или timeout → `ShutdownIncomplete` със запазена причина.

## 2. Single-Writer Lock и Runtime Descriptor (`internal/daemoninfra/lock`)
- Първи lock върху празна директория успява и създава `daemon.lock` с `0600`.
- Втори конкурентен lock (в същия процес или в реален child процес) отказва с `daemon.ErrAlreadyRunning`, без да поврежда `daemon.json` или `daemon.sock`.
- Crash recovery: след освобождаване на lock-а (симулирано затваряне/убиване без cleanup) при останали stale `daemon.sock` и `daemon.json`, новият daemon придобива lock-а, премахва stale сокета и презаписва `daemon.json` атомарно.
- Защита на файловете: ако на пътя на `daemon.sock` стои обикновен файл или symlink (не socket), stale cleanup отказва с грешка и не изтрива файла.
- `daemon.json` има права `0600` на Unix, не оставя временни файлове при грешка и се изтрива при release само ако съдържа текущия `instance_id`.

## 3. Монотонен Event Bus (`internal/daemon/eventbus`)
- Монотонна последователност `1, 2, 3, ...` при конкурентни `Publish` извиквания под `-race`.
- Атомен replay→live handoff: докато нови събития се публикуват конкурентно, клиент с `after=N` получава всяко събитие `> N` точно веднъж в строг нарастващ ред (без пропуски и без дубликати).
- Препълване на ring buffer → клиент със стар курсор получава `ResyncRequired` с актуалните `head_cursor` и `oldest_cursor`.
- Бавен subscriber (не чете канала си) → бива затворен с `ErrSlowConsumer`, докато publisher-ът и бързите subscribers продължават без блокиране.

## 4. Daemon Lifecycle и Bounded Process Cleanup (`internal/app/daemon`)
- Нормален `Start` → `Running` → `Shutdown` освобождава listeners, `daemon.json`, `daemon.sock` и `daemon.lock`.
- Регистриран активен child процес (`process.CleanupOwner`): при `Shutdown` се извиква `BeginCleanup()` и процесът се reaped-ва в рамките на бюджета.
- Бавен / блокиращ cleanup observer: `Shutdown` се връща след bounded timeout (не виси), докладва `ShutdownReport.Complete == false` и запазва pending observer-а наблюдаем.
- Повторен `Shutdown` е идемпотентен и безопасен при конкурентни извиквания под `-race`.

## 5. Unified HTTP + WS API, Auth & Reconnect (`internal/daemon/httpapi`, `internal/daemon/client`)
- HTTP заявки без/с грешен Bearer → `401 Unauthorized`.
- WS upgrade без auth / с грешен Bearer / с невалиден, изтекъл или вече използван ticket → отказ преди upgrade (`401`).
- Паритет на UDS и loopback TCP: `Health`, `Startup`, `Projects`, `WS Tickets`, `Events` работят идентично по двата транспорта.
- **WS Reconnect без загуба на approval карти:** клиент получава събитие с `cursor=N`, прекъсва WS връзката, междувременно daemon-ът публикува поредица от събития включително `approval.requested` и `approval.resolved`, клиентът се свързва отново с `after=N&instance_id=<id>` → получава всички пропуснати approval събития в ред, `stream.replay_end`, и продължава да получава нови live събития.
- Reconnect след рестарт на daemon-а (стар `instance_id`) → получава `stream.resync_required`.

## 6. End-to-End & Toolchain проверки
- Multi-process single-instance lock тест (реален втори процес опитва lock върху същата временна директория).
- Graceful shutdown с активни WS клиенти и бавен child процес под `-race`.
- `./scripts/go.sh test -count=1 ./...`
- `./scripts/go.sh test -race -count=1 ./internal/daemon/... ./internal/daemoninfra/... ./internal/app/daemon/... ./cmd/conduit/...`
- `./scripts/go.sh vet ./...`
- Cross-build: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 ./scripts/go.sh build ./...` и `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 ./scripts/go.sh build ./...`
- Статична проверка: без raw `.Lock()`/`.Unlock()` в новите пакети (само `internal/lockscope.WithMutexLock`).
