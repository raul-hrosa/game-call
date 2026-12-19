# Video Call (Etapa A) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Uma sala única de vídeo/áudio/compartilhamento de tela para amigos, protegida por senha, com backend Go emitindo tokens do LiveKit Cloud e frontend React usando os componentes prontos do LiveKit.

**Architecture:** O backend Go expõe só `POST /api/token`: valida a senha compartilhada e devolve um token de acesso para a sala fixa. O frontend (Vite + React + TS) mostra a tela de entrada (senha + `PreJoin` do LiveKit), pede o token e renderiza `LiveKitRoom` + `VideoConference`. A Etapa B (layout próprio do mockup) fica para um plano posterior, depois do primeiro teste real com os amigos.

**Tech Stack:** Go 1.22+, `github.com/livekit/protocol/auth`, `golang.org/x/time/rate`; Node 20+, Vite, React 18, TypeScript, `livekit-client`, `@livekit/components-react`, `@livekit/components-styles`, Vitest + Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-19-video-call-design.md` (mockup: https://claude.ai/artifact/HRRdsjwdt1K53Cxpv3vJ7D)

## Global Constraints

- Sala única e fixa; nome vem de `ROOM_NAME`. Sem contas, sem banco de dados, sem chat de texto.
- Chaves do LiveKit (`LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`) só em variáveis de ambiente do backend, nunca no frontend nem no repositório.
- Variáveis de ambiente: `LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`, `ROOM_NAME`, `ROOM_PASSWORD`, `PORT`, `ALLOWED_ORIGIN`.
- Endpoint: `POST /api/token`, corpo `{ "name": string, "password": string }`, resposta `{ "token": string, "url": string }`; senha errada = 401; comparação da senha em tempo constante.
- Identidade do participante = nome + sufixo curto aleatório; permissões completas (entrar, publicar áudio/vídeo/tela, assinar).
- CORS restrito a `ALLOWED_ORIGIN`; limite de tentativas por IP no endpoint.
- Navegadores alvo: Chrome/Edge desktop. Tema escuro, destaque verde-azulado `#2DD4BF`.
- Textos da interface em português do Brasil.
- Nota sobre o spec: o pacote `auth` vem de `github.com/livekit/protocol/auth` (é o que `server-sdk-go` usa por baixo); não é necessário depender do `server-sdk-go`.

## Review Focus

1. Nome vazio, só espaços ou muito longo (>32): o backend recusa com 400; o frontend nem envia.
2. Duas pessoas com o mesmo nome entram juntas: ninguém é derrubado (identidades distintas).
3. Variável de ambiente ausente: o backend falha na inicialização com mensagem que diz qual falta, em vez de subir quebrado.
4. Usuário nega permissão de câmera/microfone ou não tem câmera: ainda consegue entrar na sala.
5. Senha errada: mensagem clara na tela de entrada, sem perder o nome e os dispositivos escolhidos; muitas tentativas seguidas recebem 429.

## Estrutura de arquivos

```
backend/
  go.mod
  main.go                         # monta config, rotas e servidor
  internal/config/config.go       # Load(getenv) -> Config
  internal/config/config_test.go
  internal/token/handler.go       # POST /api/token
  internal/token/handler_test.go
  internal/httpx/middleware.go    # CORS, RateLimit
  internal/httpx/middleware_test.go
  .env.example
web/
  package.json, vite.config.ts, tsconfig.json, index.html
  src/main.tsx, src/App.tsx, src/App.test.tsx
  src/api.ts, src/api.test.ts     # fetchToken
  src/JoinPage.tsx                # senha + PreJoin
  src/RoomPage.tsx                # LiveKitRoom + VideoConference
  src/theme.css
README.md                         # como rodar e testar
```

---

### Task 1: Backend, configuração e endpoint de token

**Files:**
- Create: `backend/go.mod` (módulo `videocall`), `backend/internal/config/config.go`, `backend/internal/config/config_test.go`, `backend/internal/token/handler.go`, `backend/internal/token/handler_test.go`
- Run once: `git init` na raiz do projeto, com `.gitignore` contendo `.env`, `node_modules`, `dist`.

**Interfaces:**
- Produces:
  - `config.Config{LiveKitURL, APIKey, APISecret, RoomName, RoomPassword, Port, AllowedOrigin string}`
  - `config.Load(getenv func(string) string) (Config, error)`; o erro lista todas as variáveis obrigatórias ausentes (`PORT` tem padrão `8080`; as demais são obrigatórias).
  - `token.NewHandler(cfg config.Config, now func() time.Time) http.Handler`

- [ ] **Step 1: Teste de config.** Em `config_test.go`: `TestLoad_ok` (todas as variáveis presentes devolve a `Config` preenchida, `PORT` vazio vira `"8080"`) e `TestLoad_missing` (sem `ROOM_PASSWORD` nem `LIVEKIT_API_SECRET`, o erro contém os dois nomes).
- [ ] **Step 2:** `cd backend && go test ./internal/config/...` deve falhar (pacote inexistente).
- [ ] **Step 3: Implementar `config.Load`** em `config.go`.
- [ ] **Step 4:** o mesmo comando passa.
- [ ] **Step 5: Testes do handler** em `handler_test.go` usando `httptest`, com `cfg.RoomPassword = "segredo"` e `now` fixo:
  - `TestToken_ok`: POST `{"name":"Rafa","password":"segredo"}` → 200; JSON com `url == cfg.LiveKitURL` e `token` não vazio. Decodificar o JWT com `auth.ParseAPIToken(token)` + `.Verify(cfg.APISecret)` e verificar: `Video.Room == cfg.RoomName`, `Video.RoomJoin`, `CanPublish` e `CanSubscribe` verdadeiros, identidade começa com `"Rafa-"`, nome (`name` do token) é `"Rafa"`, expiração = `now + 6h`.
  - `TestToken_wrongPassword`: 401 e corpo sem campo `token`.
  - `TestToken_invalidName`: nome `""`, `"   "` e 33 caracteres → 400 (nome é aparado antes de validar; limite 1 a 32 caracteres, contado em runes).
  - `TestToken_sameNameDistinctIdentity`: duas chamadas com o mesmo nome geram identidades diferentes.
  - `TestToken_badJSONAndMethod`: corpo inválido → 400; método GET → 405.
- [ ] **Step 6:** `go test ./internal/token/...` falha.
- [ ] **Step 7: Implementar `NewHandler`** em `handler.go`: decodificar JSON com limite de 1 KB no corpo; `subtle.ConstantTimeCompare` na senha; `auth.NewAccessToken(key, secret)` + `AddGrant(&auth.VideoGrant{RoomJoin: true, Room: cfg.RoomName})` + `SetIdentity`, `SetName`, `SetValidFor(6*time.Hour)`; sufixo = 4 bytes de `crypto/rand` em hex. Erros respondem JSON `{"error": "..."}` em português.
- [ ] **Step 8:** `go test ./...` passa.
- [ ] **Step 9: Commit** `feat(backend): endpoint de token e configuração`.

### Task 2: Backend, CORS, limite de tentativas e servidor

**Files:**
- Create: `backend/internal/httpx/middleware.go`, `backend/internal/httpx/middleware_test.go`, `backend/main.go`, `backend/.env.example`

**Interfaces:**
- Consumes: `config.Load`, `token.NewHandler` (Task 1).
- Produces:
  - `httpx.CORS(allowedOrigin string, next http.Handler) http.Handler`
  - `httpx.RateLimit(perMinute int, next http.Handler) http.Handler`

- [ ] **Step 1: Testes** em `middleware_test.go`:
  - `TestCORS_allowedOrigin`: requisição com `Origin` igual ao permitido recebe `Access-Control-Allow-Origin` com esse valor; `OPTIONS` (preflight) responde 204 com `Allow-Methods: POST, OPTIONS` e `Allow-Headers: Content-Type`, sem chamar `next`.
  - `TestCORS_otherOrigin`: origem diferente não recebe o cabeçalho `Allow-Origin`.
  - `TestRateLimit`: com `perMinute = 3`, as 3 primeiras requisições do mesmo `RemoteAddr` passam e a 4ª recebe 429; outro IP ainda passa.
- [ ] **Step 2:** `go test ./internal/httpx/...` falha.
- [ ] **Step 3: Implementar** os dois middlewares. `RateLimit`: um `rate.Limiter` por IP (host de `RemoteAddr`) em mapa protegido por mutex, burst = `perMinute`; limpar entradas ociosas periodicamente com uma goroutine simples (decisão sua, sem dependência extra).
- [ ] **Step 4:** `go test ./...` passa.
- [ ] **Step 5: `main.go`:** carregar config com `os.Getenv` (se falhar, imprimir o erro e sair com código 1); registrar `POST /api/token` embrulhado em `CORS` e `RateLimit(10, ...)`; rota `GET /healthz` devolvendo 200; servidor com `ReadHeaderTimeout` de 5 s. Se existir um arquivo `.env`, carregá-lo só em desenvolvimento (o próprio `main` lê o arquivo linha a linha, sem dependência nova; não sobrescreve variáveis já definidas).
- [ ] **Step 6: `.env.example`** com as 7 variáveis e valores de exemplo (`ALLOWED_ORIGIN=http://localhost:5173`, `LIVEKIT_URL=wss://SEU-PROJETO.livekit.cloud`).
- [ ] **Step 7: Verificação manual:** com um `.env` real, `go run .` e, em outro terminal, `curl -s -X POST localhost:8080/api/token -d '{"name":"Rafa","password":"<senha>"}'` devolve token e url; com senha errada devolve 401.
- [ ] **Step 8: Commit** `feat(backend): CORS, rate limit e servidor`.

### Task 3: Frontend, scaffold e cliente da API

**Files:**
- Create: `web/` (Vite react-ts), `web/src/api.ts`, `web/src/api.test.ts`; Modify: `web/vite.config.ts`
- Dependências: `livekit-client`, `@livekit/components-react`, `@livekit/components-styles`; dev: `vitest`, `jsdom`, `@testing-library/react`, `@testing-library/user-event`, `@testing-library/jest-dom`.

**Interfaces:**
- Produces:
  - `type TokenResponse = { token: string; url: string }`
  - `class ApiError extends Error { status: number }`
  - `fetchToken(name: string, password: string): Promise<TokenResponse>`; base da URL = `import.meta.env.VITE_API_URL ?? ''`.

- [ ] **Step 1:** criar o projeto (`npm create vite@latest web -- --template react-ts`), instalar dependências, configurar Vitest (ambiente `jsdom`, setup com `@testing-library/jest-dom`) e proxy do Vite `/api` → `http://localhost:8080`.
- [ ] **Step 2: Testes** em `api.test.ts` com `fetch` simulado (`vi.stubGlobal`):
  - `fetchToken("Rafa","x")` faz `POST /api/token` com `Content-Type: application/json` e corpo `{name, password}`, e devolve `{token, url}` num 200.
  - 401 → rejeita com `ApiError` de `status === 401` e mensagem `"Senha incorreta."`.
  - 429 → `ApiError` 429 com `"Muitas tentativas. Aguarde um minuto."`.
  - falha de rede (fetch rejeita) → `ApiError` com `status === 0` e `"Não foi possível falar com o servidor."`.
- [ ] **Step 3:** `npm test` falha; **Step 4:** implementar `api.ts`; **Step 5:** `npm test` passa.
- [ ] **Step 6: Commit** `feat(web): scaffold e cliente da API`.

### Task 4: Frontend, entrada e sala

**Files:**
- Create: `web/src/JoinPage.tsx`, `web/src/RoomPage.tsx`, `web/src/theme.css`, `web/src/App.test.tsx`; Modify: `web/src/App.tsx`, `web/src/main.tsx`

**Interfaces:**
- Consumes: `fetchToken`, `ApiError` (Task 3).
- Produces:
  - `type JoinChoices = { username: string; videoEnabled: boolean; audioEnabled: boolean; videoDeviceId?: string; audioDeviceId?: string }` (compatível com `LocalUserChoices` do LiveKit)
  - `JoinPage({ onJoin }: { onJoin: (choices: JoinChoices, password: string) => Promise<void> })`: campo "Senha da sala" (tipo `password`, com `<label>`) acima do `PreJoin` do `@livekit/components-react`, configurado em português (`defaults` com câmera desligada, `persistUserChoices`). Mostra o erro de senha acima do formulário, sem desmontar o `PreJoin`, para manter nome e dispositivos.
  - `RoomPage({ token, serverUrl, choices, onDisconnected })`: `LiveKitRoom` com `connect`, `audio={choices.audioEnabled}`, `video={choices.videoEnabled}`, `options` com `audioCaptureDefaults.deviceId` e `videoCaptureDefaults.deviceId`, `data-lk-theme="default"`, contendo `<VideoConference />`; `onDisconnected` volta à entrada.
  - `App`: estado `join | room`; `onJoin` chama `fetchToken(choices.username, password)`; sucesso → sala; `ApiError` → mensagem na tela de entrada.

- [ ] **Step 1: Testes** em `App.test.tsx`, com `vi.mock` de `@livekit/components-react` (`PreJoin` simulado com um botão "Entrar" que chama `onSubmit` com `{username:"Rafa", videoEnabled:false, audioEnabled:true}`; `LiveKitRoom` e `VideoConference` simulados renderizando `data-testid="room"`) e de `./api`:
  - senha correta: preencher senha, clicar "Entrar" → aparece `room`, e `fetchToken` foi chamado com `("Rafa", "segredo")`.
  - senha errada (`fetchToken` rejeita `ApiError(401)`): continua na entrada, exibe "Senha incorreta." e o `PreJoin` segue montado.
  - senha vazia: não chama `fetchToken` e exibe "Digite a senha da sala."
  - `onDisconnected` da sala volta à tela de entrada.
- [ ] **Step 2:** `npm test` falha; **Step 3:** implementar os três componentes e `theme.css` (importa `@livekit/components-styles` e define `--lk-accent-bg: #2DD4BF` e fundo `#0F1115`); **Step 4:** `npm test` e `npm run build` passam.
- [ ] **Step 5: Commit** `feat(web): entrada e sala com componentes do LiveKit`.

### Task 5: Verificação ponta a ponta e README

**Files:**
- Create: `README.md`

- [ ] **Step 1: README** com: pré-requisitos (Go, Node, projeto no LiveKit Cloud), onde achar URL/chave/segredo, como preencher `backend/.env`, comandos para rodar (`go run .` em `backend/`, `npm run dev` em `web/`), variável `VITE_API_URL` para produção, e o aviso de que o `.env` nunca vai para o repositório.
- [ ] **Step 2: Teste manual com duas janelas** (uma anônima), seguindo esta lista e anotando falhas:
  1. Entrar com senha errada → mensagem de erro; com a certa → entra.
  2. Duas janelas com o mesmo nome entram sem se derrubar.
  3. Entrar com a câmera desligada; ligar depois; trocar de microfone e de câmera durante a chamada.
  4. Mutar e desmutar; o outro lado vê o indicador.
  5. Compartilhar uma janela de jogo; a outra janela vê a tela em destaque; parar o compartilhamento.
  6. Negar a permissão de câmera no navegador: ainda entra na sala.
  7. Fechar o backend com a sala aberta: quem já está na chamada continua conectado (o token já foi emitido).
- [ ] **Step 3:** `go test ./...` e `npm test` passam; `npm run build` gera `dist/`.
- [ ] **Step 4: Commit** `docs: README e checklist de teste manual`.

---

## Fora deste plano (Etapa B)

Layout próprio conforme o mockup (tela em destaque, lista "Na sala", barra de controles customizada), e, se virarem necessidade, espectador sem publicação e várias salas. Entram num plano novo depois do primeiro teste com os amigos.
