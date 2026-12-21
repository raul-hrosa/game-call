# Histórico de sessões e eventos Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** O backend Go recebe os webhooks do LiveKit e os eventos do navegador, guarda sessões e eventos no SQLite sem perder nada numa queda, e uma página `/admin` mostra a lista.

**Architecture:** O handler grava o evento bruto em `events_raw` (caixa de saída) antes de responder 200 e avisa um worker por um channel. O banco é a fonte da verdade: a partida do servidor e uma varredura periódica reenfileiram o que não foi processado. O worker aplica cada evento a `sessions` e `session_events` em uma transação; um reaper fecha sessões presas e apaga dados antigos.

**Tech Stack:** Go 1.26, `modernc.org/sqlite` (sem cgo, via `database/sql`), `github.com/livekit/protocol` (`auth`, `webhook`), `github.com/golang-jwt/jwt/v5`, `log/slog`; React 19 + Vite + TypeScript + Vitest.

**Spec:** `docs/superpowers/specs/2026-12-21-historico-sessoes-design.md`

## Global Constraints

- Go não está instalado nesta máquina; use Docker. Defina uma vez no shell: `GO='docker run --rm -v "$PWD/backend:/src" -v videocall-gomod:/go/pkg/mod -w /src golang:1.26 go'` e rode `$GO test ./... -race`. Se `go` existir no PATH, use-o direto.
- Driver SQLite: `modernc.org/sqlite` (nome do driver `"sqlite"`); sem cgo. Uma conexão de escrita (`SetMaxOpenConns(1)`), WAL e `busy_timeout`.
- Tempos no banco são inteiros em milissegundos Unix; a API Go usa `time.Time`.
- Nunca guardar senha, token ou IP. Ids e rótulos de dispositivo não são enviados pelo navegador.
- Eventos do LiveKit aceitos: `participant_joined`, `participant_left`, `participant_connection_aborted`, só da sala `ROOM_NAME`; os outros recebem 200 e são ignorados.
- Eventos do navegador aceitos (qualquer outro tipo = 400): `reconnecting`, `reconnected`, `connection_quality`, `media_error`, `device_changed`. Lote de até 20 eventos; corpo até 16 KB; `detail` até 512 bytes.
- `end_reason` ∈ `left`, `aborted`, `timeout`. Padrões: `DB_PATH=./data/videocall.db`, `STALE_AFTER=12h`, `QUEUE_SIZE=256`, `RETENTION_DAYS=90`. Novas variáveis obrigatórias: `ADMIN_PASSWORD`, `ADMIN_JWT_SECRET`.
- Token de administrador: JWT HS256 assinado com `ADMIN_JWT_SECRET`, validade 1 h. Guardado só em memória no navegador.
- Rotas novas: `POST /api/livekit/webhook`, `POST /api/events`, `POST /api/admin/login`, `GET /api/admin/sessions`, `GET /api/admin/sessions/{id}/events`, `GET /readyz`. `/healthz` continua.
- Um worker (preserva a ordem por participante). Encerramento: `http.Server.Shutdown`, depois fechar a fila, esvaziar e só então fechar o banco.
- Mensagens de commit em português no estilo do histórico (`feat(backend): ...`). Textos de interface em português do Brasil. Testes seguem o estilo atual (`httptest`, pacotes `_test` no mesmo pacote).
- Chamadas feitas por `modernc.org/sqlite`, `webhook.ReceiveWebhookEvent` e `jwt/v5` devem ser conferidas contra a versão instalada (`go doc`) antes de usar.

## Review Focus

1. Webhook reenviado (mesmo id do evento): uma única sessão, sem duplicata. Teste em Task 8.
2. `participant_left` chega antes de `participant_joined`: a sessão sai completa e fechada, e o `joined` tardio não a reabre. Teste em Task 5.
3. Evento do navegador chega antes da sessão existir, ou a sessão nunca chega: espera e é aplicado depois; passado o limite vira órfão, nunca se perde. Teste em Task 5.
4. Servidor cai com eventos gravados e não processados: ao subir de novo são aplicados exatamente uma vez. Teste em Task 6.
5. Confusão de credenciais: token de outra sala, expirado ou de admin em `/api/events`; token da sala em `/api/admin/*`. Fila cheia não bloqueia o handler nem perde evento. Testes em Tasks 6, 9 e 10.

---

## Estrutura de arquivos

Backend (`backend/`):
- `internal/config/config.go` (modificar): variáveis novas.
- `internal/store/`: `store.go` (abrir, migrar, ping), `migrations/001_init.sql`, `raw.go` (caixa de saída), `tx.go` (operações dentro da transação), `read.go` (leituras do admin, reaper), `types.go`.
- `internal/worker/`: `queue.go`, `processor.go`, `runner.go`, `reaper.go`.
- `internal/ingest/`: `webhook.go`, `events.go`.
- `internal/admin/`: `auth.go`, `handlers.go`.
- `internal/httpx/middleware.go` (modificar): CORS com GET e `Authorization`, `Limiter` reutilizável, `Logging`.
- `main.go` (modificar): montagem, `slog`, `/readyz`, encerramento limpo.

Frontend (`web/src/`): `api.ts` (modificar), `sessionReporter.ts` e `useSessionReporter.ts`, `AdminPage.tsx`, `adminFormat.ts`, `App.tsx` e `RoomPage.tsx` (modificar).

---

### Task 1: Configuração

**Files:**
- Modify: `backend/internal/config/config.go`, `backend/internal/config/config_test.go`, `backend/.env.example`, `.gitignore` (adicionar `backend/data/`)

**Interfaces:**
- Produces: campos novos em `config.Config`: `DBPath, AdminPassword, AdminJWTSecret string; StaleAfter time.Duration; QueueSize, RetentionDays int`.

- [ ] **Step 1: Escrever os testes que falham** em `config_test.go`: `TestLoad_adminObrigatorio` (sem `ADMIN_PASSWORD` e `ADMIN_JWT_SECRET` o erro lista as duas), `TestLoad_padroes` (`DBPath=="./data/videocall.db"`, `StaleAfter==12*time.Hour`, `QueueSize==256`, `RetentionDays==90`), `TestLoad_valoresInvalidos` (`STALE_AFTER=abc`, `QUEUE_SIZE=0`, `RETENTION_DAYS=-1` e `ADMIN_JWT_SECRET` com menos de 32 caracteres dão erro). Ajustar os testes existentes para incluir as variáveis obrigatórias novas.
- [ ] **Step 2: Rodar `$GO test ./internal/config` e ver falhar.**
- [ ] **Step 3: Implementar** em `Load`: ler as variáveis novas; obrigatórias entram na lista `missing`; opcionais têm o padrão acima; valor inválido retorna erro que nomeia a variável. `ADMIN_JWT_SECRET` exige 32 caracteres ou mais.
- [ ] **Step 4: Rodar `$GO test ./internal/config` e ver passar.**
- [ ] **Step 5: Atualizar `.env.example`** com as variáveis novas e comentário curto; commit `feat(backend): configuração do histórico e do administrador`.

### Task 2: Banco SQLite e migrações

**Files:**
- Create: `backend/internal/store/store.go`, `types.go`, `migrations/001_init.sql`
- Test: `backend/internal/store/store_test.go`
- Modify: `backend/go.mod`, `go.sum` (`go get modernc.org/sqlite`)

**Interfaces:**
- Produces:
  - `func Open(path string) (*Store, error)`: cria a pasta se faltar, abre com WAL, `busy_timeout` e uma conexão, aplica as migrações embutidas (`embed`) e registra a versão em `schema_version`.
  - `func (s *Store) Close() error`, `func (s *Store) Ping(ctx context.Context) error`.
  - `type RawEvent struct { ID int64; Source, DedupKey, Type, Identity, ParticipantSID string; OccurredAt, ReceivedAt time.Time; Payload []byte; ProcessedAt *time.Time; Attempts int }`.
  - `type Session struct { ID int64; Identity, Name, ParticipantSID string; JoinedAt time.Time; LeftAt *time.Time; EndReason string; Reconnects, MediaErrors int }`.
  - `type SessionEvent struct { ID int64; SessionID *int64; Type string; OccurredAt time.Time; Detail []byte }`.
- O esquema segue o design: `events_raw` (`dedup_key` UNIQUE), `sessions` (`participant_sid` UNIQUE), `session_events` (`session_id` anulável), mais índice em `events_raw(processed_at)` e em `sessions(identity, left_at)`.

- [ ] **Step 1: Teste que falha** `TestOpen_criaEsquema`: abre em `t.TempDir()/sub/t.db`, `Ping` ok, as três tabelas existem; `TestOpen_migracaoIdempotente`: abrir duas vezes o mesmo arquivo não falha.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar `Open`/`Close`/`Ping` e o SQL de `001_init.sql`.**
- [ ] **Step 4: Rodar `$GO test ./internal/store` e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): banco SQLite e migrações`.

### Task 3: Caixa de saída (`events_raw`)

**Files:**
- Create: `backend/internal/store/raw.go`
- Test: `backend/internal/store/raw_test.go`

**Interfaces:**
- Consumes: `Store`, `RawEvent` (Task 2).
- Produces:
  - `func (s *Store) InsertRaw(ctx context.Context, e RawEvent) (id int64, inserted bool, err error)`: `INSERT ... ON CONFLICT(dedup_key) DO NOTHING`; em duplicata devolve `inserted=false` e o id da linha existente.
  - `func (s *Store) GetRaw(ctx context.Context, id int64) (RawEvent, error)`.
  - `func (s *Store) ListUnprocessed(ctx context.Context, limit int) ([]RawEvent, error)`: ordem por `id` crescente, só `processed_at IS NULL`.

- [ ] **Step 1: Testes que falham:** `TestInsertRaw_duplicataNaoInsere` (segundo insert com a mesma `DedupKey`: `inserted==false`, mesmo id, uma linha só); `TestListUnprocessed_ordemELimite` (3 inseridos, 1 marcado processado direto por SQL no teste; lista devolve 2 em ordem de id e respeita `limit`).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** as três funções.
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): caixa de saída de eventos`.

### Task 4: Operações transacionais e leituras

**Files:**
- Create: `backend/internal/store/tx.go`, `read.go`
- Test: `backend/internal/store/tx_test.go`, `read_test.go`

**Interfaces:**
- Consumes: tipos da Task 2.
- Produces:
  - `func (s *Store) InTx(ctx context.Context, fn func(tx *Tx) error) error`: commit se `fn` retorna nil, rollback caso contrário.
  - `type Join struct { SID, Identity, Name string; JoinedAt time.Time }`
  - `func (t *Tx) UpsertJoin(ctx context.Context, j Join) (int64, error)`: cria a sessão ou devolve o id da existente (por `participant_sid`), sem alterá-la.
  - `func (t *Tx) CloseSession(ctx context.Context, sid string, leftAt time.Time, reason string) error`: só altera se `left_at IS NULL`.
  - `func (t *Tx) FindOpenSession(ctx context.Context, identity string) (id int64, ok bool, err error)`: a sessão aberta mais recente da identidade.
  - `func (t *Tx) InsertSessionEvent(ctx context.Context, e SessionEvent) error`
  - `func (t *Tx) MarkProcessed(ctx context.Context, rawID int64, at time.Time) error`, `func (t *Tx) BumpAttempts(ctx context.Context, rawID int64) error`
  - `func (s *Store) ListSessions(ctx context.Context, beforeID int64, limit int) ([]Session, error)`: `id` decrescente; `beforeID==0` = do começo; preenche `Reconnects` (eventos `reconnected`) e `MediaErrors` (eventos `media_error`).
  - `func (s *Store) ListSessionEvents(ctx context.Context, sessionID int64) ([]SessionEvent, error)`: por `occurred_at` crescente.
  - `func (s *Store) CloseStale(ctx context.Context, joinedBefore, now time.Time) (int64, error)`: fecha abertas com `joined_at < joinedBefore`, `end_reason='timeout'`, `left_at=now`; devolve quantas.
  - `func (s *Store) PurgeBefore(ctx context.Context, cutoff time.Time) (int64, error)`: apaga sessões fechadas com `left_at < cutoff` (e seus `session_events`) e eventos brutos processados com `received_at < cutoff`.

- [ ] **Step 1: Testes que falham:** `TestInTx_rollbackEmErro`; `TestUpsertJoin_idempotente` (duas chamadas, um id); `TestCloseSession_soUmaVez` (segunda chamada com outro motivo não altera); `TestFindOpenSession_maisRecente`; `TestListSessions_contadoresECursor`; `TestCloseStale`; `TestPurgeBefore_naoApagaAbertas`.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** (SQL direto com `database/sql`, sem ORM).
- [ ] **Step 4: Rodar `$GO test ./internal/store -race` e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): sessões, eventos e consultas`.

### Task 5: Processor (regras de aplicação)

**Files:**
- Create: `backend/internal/worker/processor.go`
- Test: `backend/internal/worker/processor_test.go`

**Interfaces:**
- Consumes: `store.Store`, `store.RawEvent`, `Tx` (Tasks 2–4). Convenção do payload dos eventos do LiveKit: JSON `{"name": string, "joined_at": int64 (ms)}`; dos eventos do navegador, o `detail` JSON como veio.
- Produces:
  - `type Processor struct { Store *store.Store; Log *slog.Logger; Now func() time.Time; MaxAttempts int }`
  - `func (p *Processor) Apply(ctx context.Context, ev store.RawEvent) error`: uma transação por evento; se `ev.ProcessedAt != nil` não faz nada. Regras:
    - `participant_joined`: `UpsertJoin` (com `joined_at` do payload, ou `OccurredAt` se ausente).
    - `participant_left` / `participant_connection_aborted`: `UpsertJoin` e depois `CloseSession` (`left` / `aborted`, `leftAt = OccurredAt`).
    - tipos do navegador: `FindOpenSession(identity)`; se achar, `InsertSessionEvent`; se não e `ev.Attempts < MaxAttempts`, `BumpAttempts` e deixa sem processar; se não e passou do limite, `InsertSessionEvent` com `SessionID=nil` (órfão).
    - sempre `MarkProcessed` na mesma transação, exceto no caso de espera.

- [ ] **Step 1: Testes que falham** (SQLite em `t.TempDir()`): `TestApply_joinedELeft` (duração = diferença, `end_reason=="left"`); `TestApply_leftAntesDoJoined` (aplicar `left` primeiro, depois `joined`: uma sessão, fechada, com o `joined_at` do payload, e o `joined` tardio não limpa `left_at`); `TestApply_naoDuplicaSessao` (mesmo evento duas vezes: uma sessão, um `processed_at`); `TestApply_abortada` (`end_reason=="aborted"`); `TestApply_eventoDoNavegadorEsperaSessao` (sem sessão: `processed_at` nulo e `Attempts==1`; após `joined` ser aplicado, reaplicar processa e liga à sessão); `TestApply_orfaoAposLimite` (com `Attempts==MaxAttempts` grava `SessionID==nil` e marca processado).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar `Apply`.** `MaxAttempts` padrão 6 quando zero.
- [ ] **Step 4: Rodar `$GO test ./internal/worker -race` e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): regras de aplicação dos eventos`.

### Task 6: Fila, runner e recuperação

**Files:**
- Create: `backend/internal/worker/queue.go`, `runner.go`
- Test: `backend/internal/worker/runner_test.go`

**Interfaces:**
- Consumes: `Processor` (Task 5), `Store.GetRaw`, `Store.ListUnprocessed`.
- Produces:
  - `type Queue struct{ ... }`; `func NewQueue(size int) *Queue`; `func (q *Queue) Enqueue(id int64) bool` (não bloqueante; `false` se cheio); `func (q *Queue) Close()`.
  - `type Runner struct { Store *store.Store; Proc *Processor; Queue *Queue; SweepEvery time.Duration; Log *slog.Logger }`
  - `func (r *Runner) Run(ctx context.Context) error`: varre uma vez na partida; a cada `SweepEvery` varre de novo (`ListUnprocessed(500)` e `Enqueue` de cada); um worker lê a fila, relê com `GetRaw` e chama `Apply`. Ao `ctx.Done()`: para a varredura, fecha a fila, esvazia o que restou e retorna.

- [ ] **Step 1: Testes que falham:** `TestQueue_cheiaNaoBloqueia` (`Enqueue` devolve `false` sem travar); `TestRunner_recuperaAposQueda` (inserir eventos brutos sem processar, criar Runner novo sobre o mesmo arquivo, rodar: sessões criadas uma vez só); `TestRunner_filaCheiaVarreduraRecupera` (fila de tamanho 1, 10 eventos inseridos: todos acabam processados); `TestRunner_encerramentoLimpo` (cancelar o contexto retorna `Run` e não vaza goroutines; usar `goleak`-like simples comparando `runtime.NumGoroutine()` com margem, ou `sync.WaitGroup` exposto no teste).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** (`select` entre `ctx.Done()`, o `Ticker` e o channel; `sync.WaitGroup` para as goroutines).
- [ ] **Step 4: Rodar `$GO test ./internal/worker -race` e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): fila, worker e recuperação`.

### Task 7: Reaper

**Files:**
- Create: `backend/internal/worker/reaper.go`
- Test: `backend/internal/worker/reaper_test.go`

**Interfaces:**
- Consumes: `Store.CloseStale`, `Store.PurgeBefore`.
- Produces: `type Reaper struct { Store *store.Store; StaleAfter, Retention, Every time.Duration; Now func() time.Time; Log *slog.Logger }`, `func (r *Reaper) Once(ctx context.Context) error` e `func (r *Reaper) Run(ctx context.Context)` (executa `Once` a cada `Every` até o contexto acabar).

- [ ] **Step 1: Testes que falham:** `TestReaper_fechaSessaoPresa` (sessão aberta há 13 h com `StaleAfter=12h` vira `timeout`); `TestReaper_naoMexeEmSessaoRecente`; `TestReaper_retencao` (sessão fechada há 100 dias com `Retention=90d` some; uma de 10 dias fica).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.**
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): reaper de sessões presas e retenção`.

### Task 8: Webhook do LiveKit

**Files:**
- Create: `backend/internal/ingest/webhook.go`
- Test: `backend/internal/ingest/webhook_test.go`

**Interfaces:**
- Consumes: `store.InsertRaw`; `config.Config` (`APIKey`, `APISecret`, `RoomName`).
- Produces:
  - `type Enqueuer interface{ Enqueue(id int64) bool }` (satisfeito por `*worker.Queue`).
  - `func NewWebhookHandler(cfg config.Config, st *store.Store, q Enqueuer, log *slog.Logger) http.Handler`: `POST` apenas; valida a assinatura com `webhook.ReceiveWebhookEvent` (401 se inválida); ignora (200) sala diferente e tipos fora da lista; grava com `Source="livekit"`, `DedupKey` = id do evento (se vier vazio, `tipo|sid|criadoEm`), `OccurredAt` = horário do evento, payload `{"name","joined_at"}`; responde 200 e chama `q.Enqueue(id)` só se foi inserido.

- [ ] **Step 1: Testes que falham** (gerar o webhook assinado no teste com a mesma biblioteca/`auth` e o `Authorization` correto): `TestWebhook_assinaturaInvalida` (401, nada gravado); `TestWebhook_joinedGravaEEnfileira` (uma linha, `Enqueue` chamado com o id); `TestWebhook_reenvioNaoDuplica` (mesmo id de evento duas vezes: uma linha, `Enqueue` chamado uma vez); `TestWebhook_outraSalaEIgnoradaComOk`; `TestWebhook_tipoIgnorado` (ex.: `track_published` devolve 200 sem gravar); `TestWebhook_metodoErrado` (405).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar.** Limitar o corpo lido (por exemplo `http.MaxBytesReader`, 64 KB).
- [ ] **Step 4: Rodar `$GO test ./internal/ingest -race` e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): webhook do LiveKit`.

### Task 9: Middlewares (CORS, limitador, logs) e eventos do navegador

**Files:**
- Modify: `backend/internal/httpx/middleware.go`, `middleware_test.go`
- Create: `backend/internal/ingest/events.go`
- Test: `backend/internal/ingest/events_test.go`

**Interfaces:**
- Produces em `httpx`:
  - CORS passa a responder `Access-Control-Allow-Methods: GET, POST, OPTIONS` e `Access-Control-Allow-Headers: Content-Type, Authorization` (atualizar a asserção do teste existente).
  - `type Limiter struct{ ... }`, `func NewLimiter(perMinute int) *Limiter`, `func (l *Limiter) Allow(key string) bool`; `RateLimit` passa a usá-lo, mantendo seu comportamento e seus testes.
  - `func Logging(log *slog.Logger, next http.Handler) http.Handler`: registra método, caminho (sem query), status e duração; nunca cabeçalhos nem corpo.
- Produces em `ingest`: `func NewEventsHandler(cfg config.Config, st *store.Store, q Enqueuer, log *slog.Logger) http.Handler` — `POST`; lê `Authorization: Bearer <token>`, valida com `auth.ParseAPIToken` + `Verify(cfg.APISecret)`, exige `Video.Room == cfg.RoomName`; a identidade vem do token. Corpo `{"events":[{"id":string,"type":string,"at":int64(ms),"detail":object}]}`. Limite por identidade com `httpx.Limiter` (120 por minuto). Grava cada evento (`Source="browser"`, `DedupKey` = `"b:"+identity+":"+id`), enfileira os inseridos e responde 202.

- [ ] **Step 1: Testes que falham.** `middleware_test.go`: `TestCORS_permiteGetEAuthorization`, `TestLimiter_porChave` (chaves independentes), `TestLogging_naoVazaCabecalhos` (buffer de `slog` não contém o valor de `Authorization` e contém status e caminho). `events_test.go`: `TestEvents_semToken` e `TestEvents_tokenInvalido` (401); `TestEvents_tokenDeOutraSala` (403); `TestEvents_tokenDeAdmin` (JWT de admin no cabeçalho: 401); `TestEvents_tipoDesconhecido` (400); `TestEvents_loteGrande` (21 eventos: 400); `TestEvents_detailGrande` (400); `TestEvents_ok` (identidade do token gravada, `Enqueue` chamado); `TestEvents_reenvioNaoDuplica`; `TestEvents_limitePorIdentidade` (429 após o limite, outra identidade segue passando).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** os três itens de `httpx` e o handler.
- [ ] **Step 4: Rodar `$GO test ./... -race` e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): eventos do navegador e middlewares`.

### Task 10: Administrador

**Files:**
- Create: `backend/internal/admin/auth.go`, `handlers.go`
- Test: `backend/internal/admin/admin_test.go`

**Interfaces:**
- Consumes: `store.ListSessions`, `store.ListSessionEvents`; `config.Config` (`AdminPassword`, `AdminJWTSecret`).
- Produces:
  - `func NewLoginHandler(cfg config.Config) http.Handler`: `POST {"password"}`; compara em tempo constante (hash SHA-256 dos dois lados antes de comparar); 401 se errada; 200 com `{"token": string}` (JWT HS256, 1 h, claim `role:"admin"`).
  - `func RequireAdmin(cfg config.Config, next http.Handler) http.Handler`: exige `Authorization: Bearer <jwt>` válido, não expirado e com `role=="admin"`; senão 401.
  - `func NewSessionsHandler(st *store.Store) http.Handler`: `GET ?before=<id>&limit=<n>` (limite padrão 50, máximo 200; valor inválido = 400); devolve `{"sessions":[{id,name,identity,joined_at,left_at,end_reason,reconnects,media_errors}], "next_before": id|null}`.
  - `func NewSessionEventsHandler(st *store.Store) http.Handler`: `GET`, id vindo de `r.PathValue("id")` (inválido = 400); devolve `{"events":[{type,at,detail}]}`.

- [ ] **Step 1: Testes que falham:** `TestLogin_senhaErrada` (401), `TestLogin_ok` (token que passa em `RequireAdmin`); `TestRequireAdmin_semToken`, `_tokenExpirado`, `_assinaturaDeOutroSegredo`, `_tokenDaSalaNaoServe` (JWT do LiveKit com a API secret: 401); `TestSessions_paginacao` (limite 2, `next_before` leva à página seguinte); `TestSessions_limiteInvalido` (400); `TestSessionEvents_idInvalido` (400) e `_ok`.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** com `github.com/golang-jwt/jwt/v5`.
- [ ] **Step 4: Rodar e ver passar.**
- [ ] **Step 5: Commit** `feat(backend): login e consultas do administrador`.

### Task 11: Montagem no `main.go`

**Files:**
- Modify: `backend/main.go`
- Test: `backend/main_test.go` (novo; testa a montagem por uma função `newServer`)
- Modify: `README.md` (seção do histórico: variáveis, webhook no painel do LiveKit Cloud, túnel local)

**Interfaces:**
- Consumes: tudo acima.
- Produces: `func newServer(cfg config.Config, st *store.Store, q *worker.Queue, log *slog.Logger) http.Handler` montando o `ServeMux` com as rotas das Global Constraints. `/api/token`, `/api/events`, `/api/admin/login` e as rotas de leitura levam CORS; o webhook não. O login leva `RateLimit(5, ...)`; as leituras do admin passam por `RequireAdmin`; tudo por `Logging`. `/readyz` responde 200 se `Ping` passar, 503 senão.

- [ ] **Step 1: Teste que falha:** `TestNewServer_rotas` (cada rota responde algo diferente de 404; `/readyz` devolve 200 com banco aberto e 503 com banco fechado).
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar `newServer` e o `main`:** `slog` JSON no stdout; `signal.NotifyContext(SIGINT, SIGTERM)`; abrir o banco; subir `Runner` e `Reaper` em goroutines com `WaitGroup`; ao sinal: `srv.Shutdown` com timeout de 10 s, cancelar o contexto, esperar o `WaitGroup`, `queue.Close()` já feito pelo runner, e só então `st.Close()`. Substituir o `log.Fatal`/`log.Printf` por `slog`.
- [ ] **Step 4: Rodar `$GO test ./... -race` e `$GO vet ./...`; ver tudo passar.**
- [ ] **Step 5: Commit** `feat(backend): montagem, readyz e encerramento limpo`.

### Task 12: Frontend: relatório de eventos

**Files:**
- Modify: `web/src/api.ts`, `web/src/RoomPage.tsx`
- Create: `web/src/sessionReporter.ts`, `web/src/useSessionReporter.ts`
- Test: `web/src/sessionReporter.test.ts`, `web/src/api.test.ts` (acrescentar)

**Interfaces:**
- Produces em `api.ts`: `type ClientEvent = { id: string; type: 'reconnecting'|'reconnected'|'connection_quality'|'media_error'|'device_changed'; at: number; detail?: Record<string, string> }`, `async function sendEvents(token: string, events: ClientEvent[]): Promise<void>` (`POST /api/events`, `Authorization: Bearer`, `keepalive: true`; erros são engolidos).
- Produces em `sessionReporter.ts`: `function createReporter(opts: { send: (e: ClientEvent[]) => Promise<void>; now: () => number; newId: () => string; flushEvery?: number; maxBatch?: number }): { track(type: ClientEvent['type'], detail?: Record<string,string>): void; flush(): Promise<void>; stop(): void }`. Regras: `connection_quality` só é registrado quando o valor muda e no máximo uma vez a cada 10 s; envia ao atingir `maxBatch` (10) ou a cada `flushEvery` (5000 ms); falha de envio descarta o lote sem lançar erro.
- `useSessionReporter(token: string)`: dentro de `LiveKitRoom`, usa `useRoomContext()` e traduz `RoomEvent.Reconnecting`, `Reconnected`, `ConnectionQualityChanged` (só do participante local), `MediaDevicesError` (detalhe `{kind, reason}` com `MediaDeviceFailure.getFailure`) e `ActiveDeviceChanged` (detalhe `{kind}`); chama `flush()` ao desmontar. `RoomPage` o usa.

- [ ] **Step 1: Testes que falham:** `reporter agrupa até o lote e envia` ; `connection_quality repetido não é enviado`; `connection_quality respeita 10 s`; `falha de envio não lança erro e não repete o lote`; `flush envia o que sobrou`; em `api.test.ts`, `sendEvents manda o cabeçalho Authorization e não lança com a rede fora`.
- [ ] **Step 2: Rodar `cd web && npm test` e ver falhar.**
- [ ] **Step 3: Implementar** os três arquivos e ligar o hook no `RoomPage`.
- [ ] **Step 4: Rodar `npm test`, `npm run lint` e `npm run build`; ver passar.**
- [ ] **Step 5: Commit** `feat(web): relatório de eventos da sessão`.

### Task 13: Frontend: página de administrador

**Files:**
- Create: `web/src/AdminPage.tsx`, `web/src/adminFormat.ts`
- Modify: `web/src/api.ts`, `web/src/App.tsx`, `web/src/theme.css`
- Test: `web/src/adminFormat.test.ts`, `web/src/AdminPage.test.tsx`, `web/src/App.test.tsx` (acrescentar)

**Interfaces:**
- Produces em `api.ts`: `adminLogin(password: string): Promise<string>`, `fetchAdminSessions(token: string, before?: number): Promise<{ sessions: AdminSession[]; nextBefore: number | null }>`, `fetchAdminSessionEvents(token: string, id: number): Promise<AdminEvent[]>` (tipos `AdminSession` e `AdminEvent` espelham as respostas da Task 10, com datas já convertidas para `Date`). Erro 401 em qualquer chamada lança `ApiError` com mensagem em português.
- Produces em `adminFormat.ts`: `formatDuration(ms: number): string` (`"45 s"`, `"12 min"`, `"2 h 05 min"`) e `describeEvent(e: AdminEvent): string` (frases em português, ex.: "Conexão voltou", "Erro de microfone: permissão negada", "Trocou de câmera").
- `AdminPage`: login; lista (nome, entrada, saída ou "em andamento", duração, motivo do fim, contadores de reconexões e erros); ao clicar numa sessão mostra a linha do tempo; botão "Carregar mais" usa `nextBefore`; token só em estado do React. `App` mostra `AdminPage` quando `location.pathname === '/admin'`; textos sempre renderizados como texto (nunca HTML).

- [ ] **Step 1: Testes que falham:** `formatDuration` (casos 45 s, 12 min, 2 h 05 min, 0); `describeEvent` para cada tipo; `AdminPage` com `fetch` simulado: senha errada mostra o erro, login ok lista as sessões, sessão aberta mostra "em andamento", nome com `<script>` aparece como texto, clicar abre a linha do tempo; `App` em `/admin` mostra o login em vez da entrada da sala.
- [ ] **Step 2: Rodar e ver falhar.**
- [ ] **Step 3: Implementar** (seguir `theme.css`, sem biblioteca nova).
- [ ] **Step 4: Rodar `npm test`, `npm run lint` e `npm run build`; ver passar.**
- [ ] **Step 5: Commit** `feat(web): página de administrador`.

### Task 14: Verificação ponta a ponta

**Files:**
- Modify: `README.md` (checklist manual do histórico)

- [ ] **Step 1: Preparar o ambiente:** criar `backend/.env` com as variáveis novas; subir o backend (`$GO run .`) e o frontend (`npm run dev`); abrir um túnel (cloudflared ou ngrok) para a porta 8080 e cadastrar `https://<túnel>/api/livekit/webhook` nos webhooks do projeto no LiveKit Cloud.
- [ ] **Step 2: Percorrer o checklist e anotá-lo no README:** entrar com duas janelas e ver as duas sessões em `/admin`; sair e ver a duração; desligar a rede de uma janela por alguns segundos e ver a reconexão; negar a câmera e ver o erro de dispositivo; trocar de microfone e ver a troca; fechar a aba de forma brusca e ver a sessão terminar (`aborted` ou `left`).
- [ ] **Step 3: Teste de queda:** com uma sessão em andamento, matar o backend (`Ctrl+C` e também encerramento forçado), subir de novo e conferir que nada foi perdido nem duplicado.
- [ ] **Step 4: Rodar a suíte completa** (`$GO test ./... -race`, `$GO vet ./...`, `npm test`, `npm run lint`, `npm run build`) e ver tudo passar.
- [ ] **Step 5: Commit** `docs: checklist do histórico de sessões`.
