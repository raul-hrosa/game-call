# Reconciliação de sessões com o LiveKit Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** O backend pergunta ao LiveKit quem está na sala e fecha, como `reconciled` e com o horário do último evento conhecido, as sessões abertas cujas pessoas já saíram (webhook `participant_left` perdido), sem nunca fechar nada quando o LiveKit falha.

**Architecture:** Um pacote novo `internal/reconcile` com um `Reconciler` (goroutine com `time.Ticker` e `context`, ao lado do worker e do reaper) e uma interface `Roster` (`Identities`) que só a implementação real conhece o `server-sdk-go`. O store ganha uma consulta das sessões reconciliáveis e um fechamento condicional. O frontend mostra "Saiu (estimado)".

**Tech Stack:** Go 1.26, `github.com/livekit/server-sdk-go/v2` (`RoomServiceClient.ListParticipants`), SQLite (modernc), `prometheus/client_golang`; React 19, Vitest.

**Spec:** `docs/superpowers/specs/2026-12-21-reconciliacao-design.md`

## Global Constraints

- Go roda por Docker nesta máquina: `GO='docker run --rm -v "$PWD/backend:/src" -v videocall-gomod:/go/pkg/mod -v videocall-gocache:/root/.cache/go-build -w /src golang:1.26 go'` (com `MSYS_NO_PATHCONV=1` no Git Bash); testes com `-race`. O Docker Desktop precisa estar aberto. Não rode `gofmt -w` em diretórios inteiros (reescreve fins de linha de arquivos alheios): formate só os arquivos que você criou. Frontend: `npm test` (nunca `npx vitest`; se aparecer "Vitest failed to find the current suite", apague `web/node_modules/.vite`), `npm run lint`, `npm run build`.
- Valores fixos do design: carência **2 min** (`DefaultGrace`), timeout da chamada ao LiveKit **10 s**, intervalo padrão **5 m** (`RECONCILE_EVERY`; o valor `off` desliga), `end_reason = 'reconciled'`, rótulo do admin **"Saiu (estimado)"**.
- Horário de saída = `MAX(joined_at, último session_events.occurred_at da sessão)`; nunca anterior à entrada.
- **Erro do LiveKit nunca fecha nada.** `not_found` (sala inexistente) conta como sala vazia; qualquer outro erro descarta a passada.
- O fechamento só vale se a sessão ainda estiver aberta (`WHERE left_at IS NULL`): um `participant_left` real nunca é sobrescrito.
- Uma sessão cuja identidade tem evento bruto não processado (`events_raw.processed_at IS NULL`) fica de fora da passada.
- Privacidade: o `slog` da reconciliação usa só atributos já permitidos pelo Sentry (`err`, `count`); nada de identidade, nome ou segredo em log, métrica ou evento. O segredo do LiveKit não é logado.
- Métricas no padrão atual (struct `*Metrics` injetada, nula-segura, registro próprio): `videocall_reconcile_runs_total{result="ok|error"}`, `videocall_reconcile_sessions_closed_total`, `videocall_reconcile_last_success_timestamp_seconds`.
- Versões: fixar a versão **estável** do `server-sdk-go/v2` (não `alpha`/`beta`/`rc`; veja `go list -m -versions github.com/livekit/server-sdk-go/v2`) e conferir a API real com `go doc` antes de usar. O contato com o SDK fica **só** no arquivo `livekit_roster.go`.
- Sem tabela nova e sem migração.
- Mensagens de commit em português no estilo do histórico (`feat(backend): ...`, `feat(web): ...`), com o rodapé `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`. Testes no estilo atual (pacote ao lado, `httptest`, helpers como `openTemp`, `mustJoin`, `t0`).

## Review Focus

1. LiveKit com erro: a passada não fecha nenhuma sessão, conta `result="error"`, não avança `last_success` e devolve o erro. Teste na Task 4.
2. Carência: uma sessão ausente da lista mas que entrou há menos de 2 min continua aberta. Teste na Task 4.
3. Concorrência com o webhook: uma sessão já fechada por `participant_left` não é alterada, e fechar duas vezes a mesma sessão conta uma só. Testes nas Tasks 2 e 4.
4. Evento bruto pendente: a identidade com `participant_left` ainda não processado não é reconciliada. Teste na Task 2.
5. Sala inexistente: `not_found` vira lista vazia (e fecha as presas), outro erro vira falha. Teste na Task 5.
6. Encerramento: `Run` para ao cancelar o `ctx` mesmo com o `Roster` bloqueado numa chamada lenta. Teste na Task 4.
7. Nada sensível no log: o registro de uma passada não contém identidades nem nomes. Teste na Task 4.

---

## Estrutura de arquivos

- `backend/internal/reconcile/`: `reconcile.go` (`Roster`, `Reconciler`, `Once`, `Run`), `livekit_roster.go` (implementação real, único arquivo que importa o SDK), `reconcile_test.go`, `livekit_roster_test.go`.
- `backend/internal/store/read.go` (ou arquivo novo `reconcile.go` no mesmo pacote) e seu teste: `ListReconcilable`, `CloseReconciled`.
- `backend/internal/metrics/metrics.go` e seu teste: as três métricas e os métodos `ReconcileRun`, `ReconcileClosed`.
- `backend/internal/config/config.go`, `config_test.go`, `backend/.env.example`: `RECONCILE_EVERY`.
- `backend/main.go`, `README.md`: ligar o `Reconciler` e documentar.
- `web/src/AdminPage.tsx`, `web/src/api.ts`, `web/src/AdminPage.test.tsx`: o rótulo.

---

### Task 1: Configuração `RECONCILE_EVERY`

**Files:**
- Modify: `backend/internal/config/config.go`, `backend/.env.example`
- Test: `backend/internal/config/config_test.go`

**Interfaces:**
- Produces: campo `Config.ReconcileEvery time.Duration` (`0` = desligado). Padrão `5 * time.Minute`.

- [ ] **Step 1: Testes que falham** em `config_test.go`: `TestLoad_reconcilePadraoEDesligar` (sem a variável → `5*time.Minute`; `RECONCILE_EVERY=off` → `0`; `RECONCILE_EVERY=90s` → `90*time.Second`) e `TestLoad_reconcileInvalido` (`abc`, `-1m` e `0` dão erro citando `RECONCILE_EVERY`). Ajuste o `TestLoad_ok` existente para esperar o padrão.
- [ ] **Step 2: Rodar `$GO test ./internal/config/` e ver falhar** (não compila: falta o campo).
- [ ] **Step 3: Implementar** o campo e a leitura em `Load`, no mesmo estilo de `STALE_AFTER`: vazio → padrão, `off` (sem diferenciar maiúsculas) → `0`, duração positiva → valor, o resto vai para `invalid` com a dica `(duração positiva, ex.: 5m, ou off)`. Documente em `.env.example` (comentado, com o padrão) e no comentário de `Load`.
- [ ] **Step 4: Rodar `$GO test ./internal/config/ -race -count=1`; ver passar.**
- [ ] **Step 5: Commit** `feat(backend): configuração RECONCILE_EVERY`.

### Task 2: Consultas do store

**Files:**
- Create: `backend/internal/store/reconcile.go`
- Test: `backend/internal/store/reconcile_test.go`

**Interfaces:**
- Produces:
  - `type ReconcilableSession struct { ID int64; Identity string; JoinedAt time.Time; LastEventAt time.Time }`
  - `func (s *Store) ListReconcilable(ctx context.Context, joinedBefore time.Time, present []string) ([]ReconcilableSession, error)`: sessões com `left_at IS NULL`, `joined_at < joinedBefore`, identidade fora de `present` e sem evento bruto não processado da mesma identidade. `LastEventAt` = o maior entre `joined_at` e o último `session_events.occurred_at` da sessão. `present` vazio não gera cláusula `NOT IN`. Ordem por `id`.
  - `func (s *Store) CloseReconciled(ctx context.Context, id int64, leftAt time.Time) (closed bool, err error)`: `UPDATE sessions SET left_at = ?, end_reason = 'reconciled' WHERE id = ? AND left_at IS NULL`; `closed` é verdadeiro se alterou uma linha.
- Consumes: helpers de teste `openTemp`, `mustJoin(t, s, sid, identity, joined)`, `addEvent(t, s, sessionID, type, at)`, `t0`; para o evento bruto pendente use `InsertRaw` (veja `store.RawEvent` em `raw.go`).

- [ ] **Step 1: Testes que falham** em `reconcile_test.go`:
  - `TestListReconcilable_soAusentesAbertasForaDaCarencia`: três sessões abertas (`a` presente, `b` ausente e antiga, `c` ausente e recente) e uma fechada ausente; com `present=["a"]` e `joinedBefore` entre `b` e `c`, só `b` volta.
  - `TestListReconcilable_ultimoEventoOuEntrada`: `b` com eventos em `t0+1m` e `t0+5m` devolve `LastEventAt = t0+5m`; uma sessão sem eventos devolve `LastEventAt = JoinedAt`.
  - `TestListReconcilable_presentVazioTrazTodasAsAusentes`.
  - `TestListReconcilable_pulaIdentidadeComEventoBrutoPendente`: com um `participant_left` bruto com `processed_at` nulo para `b`, `b` não volta; depois de marcar como processado, volta.
  - `TestCloseReconciled_fechaUmaVezEComMotivo`: devolve `true` e a sessão fica com `end_reason='reconciled'` e o `left_at` dado; uma segunda chamada devolve `false` e não altera.
  - `TestCloseReconciled_naoSobrescreveSessaoJaFechada`: depois de `tx.CloseSession(..., "left")`, `CloseReconciled` devolve `false` e `end_reason` continua `left`.
- [ ] **Step 2: Rodar `$GO test ./internal/store/ -run 'Reconcil'` e ver falhar** (não compila).
- [ ] **Step 3: Implementar** as duas funções e o tipo. Monte o `NOT IN` com `?` por identidade (nada de concatenar valores); `LastEventAt` por subconsulta com `COALESCE`.
- [ ] **Step 4: Rodar `$GO test ./internal/store/ -race -count=1`; ver passar.**
- [ ] **Step 5: Commit** `feat(backend): consultas do store para reconciliar sessões`.

### Task 3: Métricas

**Files:**
- Modify: `backend/internal/metrics/metrics.go`
- Test: `backend/internal/metrics/metrics_test.go`

**Interfaces:**
- Produces:
  - `func (m *Metrics) ReconcileRun(ok bool, at time.Time)`: incrementa `videocall_reconcile_runs_total{result="ok"|"error"}`; se `ok`, define `videocall_reconcile_last_success_timestamp_seconds` como `at.Unix()`. Nulo-seguro.
  - `func (m *Metrics) ReconcileClosed(n int64)`: soma em `videocall_reconcile_sessions_closed_total`; `n <= 0` é ignorado. Nulo-seguro.

- [ ] **Step 1: Testes que falham** em `metrics_test.go`, no estilo dos de `SessionsTimedOut`: `TestReconcileRun_contaEGuardaUltimoSucesso` (um `ok` e um `error` → contadores 1 e 1, gauge igual ao `Unix()` do `ok`; um `error` depois não muda o gauge), `TestReconcileClosed_soma` (`3`, depois `0` e `-1` ignorados) e `TestReconcile_nuloNaoQuebra`. Use `metricstest.Value`.
- [ ] **Step 2: Rodar `$GO test ./internal/metrics/` e ver falhar.**
- [ ] **Step 3: Implementar** as três métricas em `New` (mesmo prefixo `videocall_`, mesma fábrica `promauto.With(reg)`) e os dois métodos.
- [ ] **Step 4: Rodar `$GO test ./internal/metrics/ -race -count=1`; ver passar.**
- [ ] **Step 5: Commit** `feat(backend): métricas da reconciliação`.

### Task 4: O `Reconciler`

**Files:**
- Create: `backend/internal/reconcile/reconcile.go`
- Test: `backend/internal/reconcile/reconcile_test.go`

**Interfaces:**
- Consumes: `store.Store.ListReconcilable` e `CloseReconciled` (Task 2); `metrics.Metrics.ReconcileRun` e `ReconcileClosed` (Task 3); `errtrack.RecoverAndRepanic`.
- Produces:
  - `const DefaultGrace = 2 * time.Minute`
  - `type Roster interface { Identities(ctx context.Context) ([]string, error) }`
  - `type Reconciler struct { Store *store.Store; Roster Roster; Every time.Duration; Grace time.Duration; Now func() time.Time; Log *slog.Logger; Metrics *metrics.Metrics }` (`Grace` zero usa `DefaultGrace`; `Every <= 0` usa 5 min; `Now` nulo usa `time.Now`)
  - `func (r *Reconciler) Once(ctx context.Context) error`
  - `func (r *Reconciler) Run(ctx context.Context)`

- [ ] **Step 1: Testes que falham** em `reconcile_test.go` (pacote `reconcile`), com um `fakeRoster` (lista, erro e opcionalmente um canal que bloqueia até o `ctx` cancelar) e o store real (`store.Open` em `t.TempDir()`):
  - `TestOnce_fechaAusenteComUltimoEvento`: sessão `b` ausente, entrou há 10 min, último evento há 4 min → fecha `reconciled` com `left_at` = esse evento; `a` presente continua aberta. `ReconcileRun(ok)` e `ReconcileClosed(1)` aparecem nas métricas.
  - `TestOnce_semEventosUsaAEntrada`.
  - `TestOnce_respeitaACarencia`: ausente mas entrou há 1 min → continua aberta.
  - `TestOnce_erroDoRosterNaoFechaNada`: `fakeRoster` devolve erro → `Once` devolve erro, nenhuma sessão fecha, `runs_total{result="error"}` = 1 e `last_success` não existe/não avança.
  - `TestOnce_naoSobrescreveSaidaReal`: sessão já fechada com `left` continua `left`.
  - `TestOnce_duasVezesFechaUmaSo`: a segunda passada devolve sem erro e `sessions_closed_total` fica em 1.
  - `TestOnce_logNaoTemIdentidadeNemNome`: com um `slog` em buffer, o texto do log depois de fechar uma sessão de identidade `fulano-1234` não contém `fulano`.
  - `TestRun_rodaLogoERepeteEParaNoCancel`: com `Every` pequeno, `Once` roda de imediato e de novo; cancelar o `ctx` faz `Run` retornar em tempo curto.
  - `TestRun_paraMesmoComRosterBloqueado`: um `Roster` que só retorna quando o `ctx` cancela; cancelar o `ctx` faz `Run` retornar.
- [ ] **Step 2: Rodar `$GO test ./internal/reconcile/` e ver falhar** (não compila).
- [ ] **Step 3: Implementar** `Once` (timeout de 10 s ao redor de `Roster.Identities`; em erro: métrica `ReconcileRun(false, now)`, `Warn` com `err`, devolve o erro; senão lista as reconciliáveis com `joinedBefore = now - Grace`, fecha cada uma com `LastEventAt`, soma só as que `CloseReconciled` devolveu `true`, `ReconcileRun(true, now)`, `Info` com `count` quando `> 0`) e `Run` (mesmo molde do `worker.Reaper.Run`: `defer errtrack.RecoverAndRepanic()`, `Ticker`, uma passada imediata, `select` em `ctx.Done()`/`tick.C`; erro da passada só vira log se `ctx.Err() == nil`).
- [ ] **Step 4: Rodar `$GO test ./internal/reconcile/ -race -count=1`; ver passar; `$GO vet ./...`.**
- [ ] **Step 5: Commit** `feat(backend): Reconciler que fecha sessões presas`.

### Task 5: O `Roster` do LiveKit

**Files:**
- Create: `backend/internal/reconcile/livekit_roster.go`
- Test: `backend/internal/reconcile/livekit_roster_test.go`
- Modify: `backend/go.mod`, `backend/go.sum`

**Interfaces:**
- Consumes: `Roster` (Task 4).
- Produces: `func NewLiveKitRoster(url, apiKey, secret, room string) Roster`. `Identities` chama `ListParticipants` da sala e devolve as `Identity` não vazias; um erro twirp `not_found` devolve lista vazia e `nil`; qualquer outro erro é devolvido (com o contexto da operação, sem o segredo).

- [ ] **Step 1: Escolher a versão.** `go list -m -versions github.com/livekit/server-sdk-go/v2`, pegue a mais recente que não seja `alpha`/`beta`/`rc`, `go get github.com/livekit/server-sdk-go/v2@<versão>` e `go mod tidy`. Confira com `go doc` o construtor `NewRoomServiceClient`, `ListParticipantsRequest{Room}` e o tipo do erro twirp para reconhecer `not_found`. Anote a versão no ledger.
- [ ] **Step 2: Testes que falham** em `livekit_roster_test.go`, contra um servidor `httptest` que atende `POST /twirp/livekit.RoomService/ListParticipants` (responda no formato que o cliente do SDK espera; confira se é protobuf ou JSON e use `proto.Marshal` de `livekit.ListParticipantsResponse` se for protobuf):
  - `TestRoster_devolveAsIdentidades`: o servidor devolve duas pessoas (e uma com identidade vazia, que é ignorada) → lista com as duas identidades; o teste confere que o pedido trouxe a sala configurada e um cabeçalho `Authorization` (sem comparar o valor do token).
  - `TestRoster_notFoundViraListaVazia`: o servidor devolve o erro twirp `not_found` → `[]`, `nil`.
  - `TestRoster_outroErroViraFalha`: o servidor devolve `500` / `internal` → erro, e a mensagem do erro não contém o segredo.
  - `TestRoster_urlWssEAceita`: `NewLiveKitRoster("ws://127.0.0.1:...", ...)` (trocando o host pelo do `httptest`) funciona; confirma a normalização de `ws(s)://` para `http(s)://`.
- [ ] **Step 3: Rodar `$GO test ./internal/reconcile/ -run Roster` e ver falhar.**
- [ ] **Step 4: Implementar** `NewLiveKitRoster` e `Identities`. Se a sala inexistente, na prática, vier como lista vazia (e não como `not_found`), o comportamento já está certo e o teste de `not_found` continua valendo para o outro caso.
- [ ] **Step 5: Rodar `$GO test ./... -race -count=1` e `$GO vet ./...`; ver passar.**
- [ ] **Step 6: Commit** `feat(backend): Roster do LiveKit com ListParticipants`.

### Task 6: Frontend, o rótulo "Saiu (estimado)"

**Files:**
- Modify: `web/src/AdminPage.tsx`, `web/src/api.ts`
- Test: `web/src/AdminPage.test.tsx`

**Interfaces:**
- Consumes: o valor `reconciled` em `end_reason` (já devolvido como está pela API de admin).

- [ ] **Step 1: Teste que falha** em `AdminPage.test.tsx`, no estilo do teste que confere `Saiu`: uma sessão com `endReason: 'reconciled'` mostra `Saiu (estimado)` na linha dela.
- [ ] **Step 2: Rodar `npm test` e ver falhar.**
- [ ] **Step 3: Implementar:** acrescente `reconciled: 'Saiu (estimado)'` em `endLabels` e o valor ao comentário do tipo `endReason` em `api.ts`.
- [ ] **Step 4: Rodar `npm test`, `npm run lint` (só o aviso que já existia no `RoomLayout`) e `npm run build`; ver passar.**
- [ ] **Step 5: Commit** `feat(web): rótulo de saída estimada no admin`.

### Task 7: Ligar no `main`, documentar e verificar de verdade

**Files:**
- Modify: `backend/main.go`, `README.md`, `backend/.env.example` (se faltar algo da Task 1)
- Test: `backend/main_test.go` (se couber um teste de ligação; veja os existentes de `newServer`)

**Interfaces:**
- Consumes: `config.Config.ReconcileEvery`, `Config.LiveKitURL`, `Config.APIKey`, `Config.APISecret`, `Config.RoomName`; `reconcile.NewLiveKitRoster`, `reconcile.Reconciler`.

- [ ] **Step 1: Ligar.** Em `main()`, depois do reaper: se `cfg.ReconcileEvery > 0`, criar o `Reconciler` (`Store: st`, `Roster: reconcile.NewLiveKitRoster(cfg.LiveKitURL, cfg.APIKey, cfg.APISecret, cfg.RoomName)`, `Every: cfg.ReconcileEvery`, `Log: log`, `Metrics: m`), contar +1 no `WaitGroup` `bg` e rodar `reconciler.Run(bgCtx)` numa goroutine. Com `off`, não cria nada. O encerramento já cancela `bgCtx` e espera `bg`.
- [ ] **Step 2: README.** Na seção do histórico: o que a reconciliação faz, `RECONCILE_EVERY` (padrão `5m`, `off`), a carência de 2 min, que a saída vira "Saiu (estimado)" com o horário do último evento, e que o reaper continua como rede de proteção. Na seção de métricas: as três métricas novas. No checklist manual: o passo "derrubar o backend por mais de 1 minuto, fechar a aba, subir de novo e ver a sessão fechar como estimada".
- [ ] **Step 3: Suíte completa:** `$GO test ./... -race -count=1`, `$GO vet ./...`, `npm test`, `npm run lint`, `npm run build`. Tudo verde.
- [ ] **Step 4: Verificação com o binário real e o LiveKit Cloud** (precisa do `backend/.env` preenchido e do Docker; sessões presas do teste de hoje existem em `backend/data/videocall.db`, ids 5 e 6, com a sala vazia): subir o backend com `RECONCILE_EVERY=1m`, esperar 90 s e conferir em `/api/admin/sessions` que as sessões que continuavam abertas com a sala vazia fecharam como `reconciled`, cada uma com `left_at` igual ao último evento dela; conferir em `/metrics` (porta interna) `videocall_reconcile_runs_total{result="ok"} >= 1` e `videocall_reconcile_sessions_closed_total` igual ao número fechado. Depois entrar na sala de verdade num navegador, esperar 3 min e conferir que a sessão dessa pessoa **não** fecha (ela está na lista do LiveKit). Se o `ListParticipants` real responder de um jeito diferente do assumido (por exemplo, `not_found` para sala vazia), registre no ledger e ajuste o `Roster`.
- [ ] **Step 5: Commit** `feat(backend): liga a reconciliação no servidor` e `docs: seção da reconciliação no README`.
