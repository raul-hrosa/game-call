# Game Call: projeto de estudo em Go

Toda sexta à noite eu jogo com meus amigos, e foi daí que veio a ideia deste projeto de estudo: uma sala nossa, com áudio, vídeo, compartilhamento de tela e chat, protegida por senha.

Fiz para aprender **Go** e aperfeiçoar o **SDD (Spec-Driven Development)**.

## Como foi feito

O código foi escrito totalmente por IA, a partir de especificações minhas:

1. Antes do código, a especificação: o que eu quero e como quero que funcione.
2. A IA implementa a partir dela.
3. Depois estudo o que foi gerado, consultando a [documentação oficial do Go](https://go.dev/doc/) em conjunto com a IA: ela me explica o código, e na documentação eu confiro se a implementação está correta e se eu aprendi certo.

## O que há no backend em Go

- API HTTP que confere a senha da sala e emite o token de acesso ao LiveKit.
- Senhas guardadas com bcrypt e limite de requisições por IP.
- Fila e worker com goroutines para processar os eventos das chamadas.
- Histórico de sessões em SQLite, que retoma o que ficou pendente se o servidor cair.
- Métricas com Prometheus, pprof e monitoramento de erros com Sentry.
- Testes automatizados.

A transmissão de áudio e vídeo fica por conta do [LiveKit Cloud](https://cloud.livekit.io). O frontend é em React, Vite e TypeScript.

O projeto está no ar na AWS, com o acesso ao ambiente de produção restrito apenas a mim.

## Estrutura

- `backend/`: servidor Go.
- `web/`: frontend.

## Pré-requisitos

- Um projeto no [LiveKit Cloud](https://cloud.livekit.io) (plano gratuito). Em **Settings → Keys**, pegue a URL (`wss://…livekit.cloud`), a API Key e o API Secret.
- Go 1.26+ **ou** Docker, para o backend.
- Node 20+, para o frontend.

## Configurar

```bash
cd backend
cp .env.example .env     # preencha LIVEKIT_URL, LIVEKIT_API_KEY, LIVEKIT_API_SECRET, ADMIN_PASSWORD e ADMIN_JWT_SECRET (ROOM_NAME e ROOM_PASSWORD são opcionais)
```

O `.env` fica fora do repositório (está no `.gitignore`). Nunca coloque a API Secret no frontend.

## Rodar

Backend (porta 8080):

```bash
cd backend && go run .
# sem Go instalado:
docker run --rm -p 8080:8080 -v "$PWD":/src -w /src golang:1.26 go run .
```

Frontend (porta 5173, com proxy de `/api` para o backend):

```bash
cd web && npm install && npm run dev
```

Abra http://localhost:5173/admin, entre com a senha de administrador e crie uma sala (veja abaixo). Cada sala tem um link próprio, como `http://localhost:5173/r/<código>`: quem abre o link digita a senha da sala e o nome, escolhe os dispositivos e entra.

## Salas (administrador)

Em `/admin`, a seção **Salas** permite:

- **Criar** uma sala com nome, senha, limite de pessoas (0 = sem limite) e, se quiser, um endereço próprio para o link. Sem endereço, o sistema gera um código aleatório.
- **Copiar o link** (`/r/<código>`) e mandar aos amigos. O link abre direto a sala; a senha continua sendo pedida.
- **Fechar/Abrir**: sala fechada não aceita novas entradas, mas quem já está dentro continua.
- **Encerrar**: fecha a sala e desconecta todos que estão nela agora. Para voltar a usá-la, clique em Abrir.
- **Editar** nome, senha e limite, e **Apagar** a sala (o link deixa de funcionar e todos são desconectados; o histórico fica).

O limite de pessoas é conferido quando alguém pede para entrar; quem já está dentro não é afetado. As senhas são guardadas com bcrypt: dá para trocar uma senha, mas não para ver a atual.

`ROOM_NAME` e `ROOM_PASSWORD` no `.env` agora são opcionais: se `ROOM_PASSWORD` estiver definida, essa sala é criada no banco na primeira subida (sem alterar uma que já exista). Depois disso, quem manda é o `/admin`. O endereço `/` sozinho não entra em sala nenhuma; só os links `/r/<código>`.

## Chat de texto

O botão **Chat** da barra abre um painel de mensagens. As mensagens viajam pelo LiveKit e também são guardadas no banco (tabela `chat_messages`), para quem entra depois ver as últimas 100 da sala. Elas ficam em texto no `DB_PATH`, só quem tem o token da sala consegue lê-las (`GET /api/chat`), o `/admin` não as mostra, e são apagadas junto com a sala ou depois de `RETENTION_DAYS` (padrão 90). Balão e nome usam a cor do avatar de quem escreveu; as suas ficam à direita.

## Histórico de sessões (administrador)

O backend guarda quem entrou, quando e por quanto tempo, e eventos da chamada (reconexão, erro e troca de dispositivo), num SQLite local (`DB_PATH`, padrão `backend/data/videocall.db`). A lista fica em `/admin`, protegida por uma senha de administrador separada da senha da sala.

Variáveis novas no `backend/.env` (veja `.env.example`): `ADMIN_PASSWORD`, `ADMIN_JWT_SECRET` (32 caracteres ou mais) e, opcionais, `DB_PATH`, `STALE_AFTER` (sessão aberta além disso vira "timeout", padrão 12h), `QUEUE_SIZE`, `RETENTION_DAYS` (padrão 90).

**Webhook do LiveKit.** Para registrar entradas e saídas o LiveKit Cloud precisa alcançar o seu servidor. No painel do projeto, em **Settings → Webhooks**, cadastre `https://<endereço público>/api/livekit/webhook`. Em desenvolvimento use um túnel para a porta 8080 (por exemplo `cloudflared tunnel --url http://localhost:8080` ou `ngrok http 8080`). Sem o webhook o histórico fica vazio.

**Como funciona.** O webhook (e os eventos do navegador em `POST /api/events`) são gravados no banco antes de responder; um worker os aplica às sessões e, se o servidor cair, retoma do que ficou pendente ao subir de novo. `GET /readyz` confere o banco; `GET /healthz` só diz que o processo está vivo.

**Reconciliação com o LiveKit.** O LiveKit só tenta entregar um webhook por cerca de 50 s: se o backend ficar fora mais que isso, o aviso de saída se perde e a sessão ficaria "em andamento" com a sala vazia. Por isso, ao subir e a cada `RECONCILE_EVERY` (padrão `5m`; `off` desliga) o backend pergunta ao LiveKit quem está na sala e fecha as sessões abertas cujas pessoas sumiram. Elas ganham o motivo **"Saiu (estimado)"**, com a saída no horário do último evento conhecido da sessão (ou na entrada, se não houve nenhum). Regras de segurança: se o LiveKit falhar, nada é fechado; quem entrou há menos de 2 minutos é poupado; uma sessão com aviso de saída ainda por processar fica de fora; e a estimativa nunca sobrescreve uma saída real. O contrário também vale: se o aviso verdadeiro do LiveKit chegar depois (um reenvio assim que o backend volta), ele substitui a estimativa pela saída exata. O reaper (`STALE_AFTER`) continua como rede de proteção.

**Checklist manual do histórico** (com o webhook cadastrado e o backend/túnel no ar):

1. Crie uma sala em `/admin`, entre pelo link dela com duas janelas (uma anônima) e abra `/admin`: as duas sessões aparecem "em andamento".
2. Saia de uma janela: a sessão ganha saída, duração e motivo "Saiu".
3. Desligue a rede de uma janela por alguns segundos e religue: a sessão mostra "Conexão caiu" e "Conexão voltou" na linha do tempo e o contador de reconexões sobe.
4. Entre negando a permissão da câmera: aparece "Erro de câmera: permissão negada".
5. Troque de microfone durante a chamada: aparece "Trocou de microfone".
6. Feche a aba de forma brusca: a sessão termina (como "Saiu" ou "Conexão caiu").
7. Com uma sessão em andamento, mate o backend (`Ctrl+C` e também encerramento forçado), suba de novo: nada some nem se repete. Uma sessão cujo aviso de saída se perdeu fecha sozinha como "Saiu (estimado)" em poucos minutos (reconciliação) ou, se a reconciliação estiver desligada, como "Sem aviso de saída" depois de `STALE_AFTER`.
8. Derrube o backend por mais de 1 minuto, feche a aba da sala enquanto ele está fora, suba o backend de novo e espere até `RECONCILE_EVERY`: a sessão fecha como "Saiu (estimado)".

## Métricas e pprof

O backend expõe métricas no formato Prometheus e o `pprof` do Go num **servidor interno**, separado da porta pública (a do túnel). Por padrão ele escuta só em `127.0.0.1:9090`; `METRICS_ADDR` muda o endereço e `METRICS_ADDR=off` desliga. A porta não pode ser a pública (`PORT`). Fora do loopback o servidor sobe, mas avisa no log: **nunca exponha essa porta na internet nem no túnel**, porque `/metrics` e `pprof` mostram detalhes internos do processo.

```bash
curl http://127.0.0.1:9090/metrics | grep videocall_
go tool pprof http://127.0.0.1:9090/debug/pprof/goroutine      # quantas goroutines e onde estão
go tool pprof http://127.0.0.1:9090/debug/pprof/heap           # memória
go tool pprof "http://127.0.0.1:9090/debug/pprof/profile?seconds=30"   # CPU por 30 s
```

Métricas do projeto (prefixo `videocall_`; além delas saem as do Go e do processo):

| Métrica | O que mostra |
|---|---|
| `http_requests_total{route,method,code}` e `http_request_duration_seconds{route}` | Requisições por rota (o padrão do mux, nunca o caminho cru) |
| `webhook_events_total{type,result}` | Webhooks do LiveKit: `stored`, `duplicate`, `ignored`, `rejected` (assinatura inválida) |
| `browser_events_total{type,result}` e `browser_batches_rejected_total{reason}` | Eventos do navegador gravados ou repetidos; lotes recusados (`auth`, `rate_limited`, `invalid`) |
| `events_applied_total{type,result}` e `event_apply_duration_seconds` | O que o worker fez: `applied`, `waiting`, `orphaned`, `ignored`, `error`, e quanto demorou |
| `queue_depth` e `queue_full_total` | Tamanho da fila em memória e quantas vezes um id não coube nela (na chegada do evento ou na varredura) e ficou para a próxima varredura |
| `outbox_pending` e `outbox_oldest_pending_age_seconds` | Eventos gravados e ainda não processados, e a idade do mais antigo. Eventos do navegador esperam a sessão por até cerca de 3 min sem problema, então só uma idade que passa disso e continua subindo indica worker parado |
| `sessions_open` | Pessoas online agora |
| `sessions_timed_out_total` e `purged_sessions_total` | Sessões fechadas por timeout (webhook de saída perdido) e apagadas pela retenção |
| `reconcile_runs_total{result}`, `reconcile_sessions_closed_total` e `reconcile_last_success_timestamp_seconds` | Passadas da reconciliação (`ok` ou `error`), sessões que ela fechou e quando foi a última passada sem erro (se parar de avançar, a consulta ao LiveKit está falhando) |
| `admin_logins_total{result}` | Logins de administrador: `success` e `failure` |
| `db_stats_errors_total` | Vezes em que o banco não respondeu na coleta (as três métricas do banco somem nessa coleta) |

Nenhum rótulo leva nome, identidade, sessão, IP ou token.

## Sentry (erros e quebras)

O Sentry avisa por e-mail quando algo quebra. O backend envia *panics* (nas requisições e nas goroutines do worker e do reaper), toda resposta 500 (como um registro `resposta 500`, sem detalhes da requisição) e **todo registro `slog` de nível `Error`** (falha de banco, worker, reaper, encerramento). O React envia exceções não tratadas, erros de renderização e falhas de conexão do LiveKit; erros de câmera e microfone (permissão negada, sem dispositivo) **não** são enviados, ficam só no histórico do admin. Sem DSN **nada é enviado**: rodar local e rodar os testes nunca fala com a rede.

**Ligar.** Crie uma conta e dois projetos no Sentry (um Go e um React; escolha a região no cadastro e confira a cota do plano gratuito) e copie o DSN de cada um:

- backend: `SENTRY_DSN` e, opcional, `SENTRY_ENVIRONMENT` (padrão `development`) no `backend/.env`;
- frontend: `VITE_SENTRY_DSN` no ambiente do `npm run build` (ou num `web/.env.local` em desenvolvimento).

O e-mail de issue nova já vem ativo no Sentry. Um DSN inválido só registra `sentry desligado` no log e o servidor sobe normalmente.

**O que nunca é enviado.** Nome, identidade, id de sessão, senhas, tokens, cabeçalhos `Authorization`, cookies, corpo e query das requisições, IP e usuário. Das requisições só seguem os cabeçalhos `Content-Type` e `Host`. Panics repetidos geram no máximo um evento por minuto. No backend, os atributos do `slog` só entram no evento se a chave estiver na lista permitida (`err`, `type`, `raw_id`, `addr`, `count`, `db`); qualquer outro é descartado. Sem gravação de sessão, sem tracing e sem *breadcrumbs* (que registrariam cliques e textos).

**Limite.** A mesma mensagem de erro gera no máximo um evento por minuto; o seguinte traz em `suprimidos` quantos foram engolidos. Isso protege a cota quando, por exemplo, o `/readyz` falha em laço.

**Limitações.** As pilhas do React em produção aparecem minificadas (não há envio de *source maps* nesta fase). Erros de configuração, que acontecem antes de o DSN ser lido, não são enviados.

**Conferir que funciona** (com um DSN de teste): suba o backend com `DB_PATH` apontando para um caminho inválido (por exemplo `/proc/x/y.db`); o erro "abrir banco" deve chegar ao Sentry e ao e-mail, sem nome nem identidade.

## Testes

```bash
cd backend && go test ./...
cd web && npm test
```

## Produção

Rode o backend com as variáveis do `.env.example` definidas no ambiente (`ALLOWED_ORIGIN` = endereço do frontend) e gere o frontend com `VITE_API_URL=https://endereco-do-backend npm run build`. A pasta `web/dist` pode ser servida por qualquer hospedagem estática. Para os amigos acessarem de fora, o frontend precisa ser servido por HTTPS (o navegador só libera câmera, microfone e compartilhamento de tela em HTTPS ou localhost).

### Docker Compose (uma máquina, HTTPS automático)

O `docker-compose.yml` sobe o backend e o Caddy, que serve o frontend e repassa `/api` na mesma origem. Atrás do Caddy o backend usa `TRUST_PROXY=true`, para o limite por IP ler o IP real do visitante em `X-Forwarded-For` (o compose já define). Não ligue essa variável sem um proxy seu na frente: qualquer cliente poderia forjar o cabeçalho e fugir do limite.

## Checklist de teste manual (duas janelas, uma anônima)

1. Entrar com senha errada mostra o erro; com a certa, entra.
2. Duas janelas com o mesmo nome entram sem se derrubar.
3. Entrar com a câmera desligada; ligar depois; trocar de microfone e de câmera durante a chamada.
4. Mutar e desmutar; o outro lado vê o indicador.
5. Compartilhar uma janela de jogo; a outra janela vê a tela em destaque; parar o compartilhamento.
6. Negar a permissão de câmera no navegador: ainda entra na sala.
7. Parar o backend com a sala aberta: quem já está na chamada continua conectado (o token já foi emitido).
