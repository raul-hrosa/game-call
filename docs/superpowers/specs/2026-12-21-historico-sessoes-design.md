# Histórico de sessões e eventos (design)

Data: 2026-12-21. Tamanho: projeto médio (módulo novo no backend, eventos do navegador, uma página de administrador).

## Intenção

O backend Go hoje só emite tokens. O dono do projeto criou o projeto para aprender Go e quer que o backend ganhe responsabilidades próprias, sem repetir o que o LiveKit já faz (chat e presença ao vivo existem no cliente do LiveKit).

Esta etapa adiciona o que o LiveKit não guarda: um **histórico da sala**, visível só para o administrador. O administrador quer ver:

- quem entrou, quando e por quanto tempo;
- durante a sessão, se a conexão caiu e voltou, se houve erro de câmera ou microfone e se a pessoa trocou de dispositivo.

O objetivo de aprendizado pesa tanto quanto o produto: o desenho usa propositalmente goroutines, channels, um worker, `database/sql`, idempotência e encerramento limpo.

## Objetivos

- Receber os webhooks do LiveKit com a assinatura validada e guardar o que chegou.
- Receber eventos que só o navegador conhece (reconexão, qualidade da conexão, erro de dispositivo, troca de dispositivo) e ligá-los à sessão da pessoa.
- Manter uma tabela de **sessões** (entrada, saída, duração, motivo do fim) e os eventos de cada sessão.
- Não perder eventos numa queda do processo (padrão "caixa de saída").
- Uma página `/admin` protegida por uma senha de administrador separada da senha da sala, com a lista de sessões e os eventos de cada uma.
- Logs estruturados (`log/slog`) e um `/readyz` que checa o banco.

## Fora de escopo (nesta etapa)

- Métricas Prometheus, Grafana e Sentry (fases seguintes, ver "Depois").
- Hospedagem e deploy. O desenvolvimento é local; o webhook é testado com um túnel.
- Avisos em tempo real (Telegram, Discord) e qualquer reação a eventos.
- Contas de usuário, várias salas, gravação.
- Estatísticas agregadas (gráficos de uso). A lista basta.

## Anti-objetivos

- Perder ou duplicar sessões em silêncio: um evento duplicado ou fora de ordem não pode corromper a lista, e uma queda do servidor não pode apagar eventos já aceitos.
- Guardar dado sensível: nunca senha, nunca token, nunca IP. Os amigos não podem ser identificados além do nome que eles mesmos digitaram.
- Qualquer pessoa sem a senha de administrador ver o histórico.

## Restrições

- O LiveKit entrega webhooks sem garantia: tenta algumas vezes e desiste. Eventos podem se repetir ou se perder (por exemplo, um `participant_left` que nunca chega).
- Eventos de conexão, qualidade e dispositivo **não existem como webhook**; só o navegador os vê (`Reconnecting`, `Reconnected`, `ConnectionQualityChanged`, `MediaDevicesError`, `ActiveDeviceChanged`).
- Banco: SQLite, driver em Go puro (`modernc.org/sqlite`, sem cgo, via `database/sql`), porque o desenvolvimento é no Windows. SQLite aceita uma escrita por vez.
- O servidor precisa ser acessível pela internet para receber webhooks do LiveKit Cloud; localmente isso exige um túnel (cloudflared ou ngrok).
- O backend atual é pequeno e dividido em pacotes (`internal/config`, `internal/httpx`, `internal/token`). Os pacotes novos seguem o mesmo estilo e a mesma cobertura de testes.

## Abordagens consideradas

1. **A. Só um registro de eventos.** Uma tabela `events`; a duração é calculada ao consultar, juntando entrada e saída. É a menor e a mais tolerante a duplicatas, mas a consulta fica complicada e uma saída perdida deixa a sessão "aberta" para o código de leitura resolver.
2. **B. Tabela de sessões com os eventos pendurados.** Cada webhook atualiza a sessão de forma idempotente, e uma goroutine (*reaper*) fecha as que ficaram abertas. A lista vira um `SELECT` simples.
3. **C. B com uma fila interna.** O handler só valida e enfileira num channel; um worker grava. É a mais didática para channels, mas sozinha perde eventos numa queda (o LiveKit já recebeu o 200).

**Escolhida: C com "caixa de saída" (*transactional outbox*)**, pelo dono do projeto. O evento bruto é gravado no banco antes do 200, e o channel é só um acelerador: o banco é a fonte da verdade, e uma varredura periódica reprocessa o que o channel não entregou. Isso une o aprendizado de channels e workers com a garantia de não perder eventos.

## Design

### Visão geral

```
LiveKit Cloud ──POST /api/livekit/webhook──┐
                                            ▼
                                  valida assinatura
                                  grava em events_raw (SQLite)
                                  responde 200
                                  envia o id ao channel (não bloqueia)
                                            │
Navegador ──POST /api/events (Bearer token da sala)──┘ (mesmo caminho a partir de "grava")
                                            │
                                            ▼
                                  worker lê o channel
                                  aplica o evento a sessions / session_events
                                  marca events_raw.processed_at
                                            ▲
        varredura (a cada 30 s) e início do servidor: reenfileiram eventos sem processed_at
        reaper (a cada 1 min): fecha sessões abertas além de STALE_AFTER

Admin ──POST /api/admin/login──► token curto ──GET /api/admin/sessions, /sessions/{id}/events
```

### Dados (SQLite)

**`events_raw`** (caixa de saída e registro bruto, nunca apagado antes da retenção):

| Coluna | Observação |
|---|---|
| `id` | chave autoincrementada |
| `source` | `livekit` ou `browser` |
| `dedup_key` | **única**; ver abaixo |
| `type` | ex.: `participant_joined`, `reconnected` |
| `identity` | identidade do LiveKit (`nome-sufixo`) |
| `participant_sid` | quando vier |
| `occurred_at` | quando aconteceu (ms) |
| `received_at` | quando o servidor recebeu |
| `payload` | JSON do evento, sem segredos |
| `processed_at` | `NULL` até o worker concluir |
| `attempts` | tentativas do worker |

`dedup_key`: para webhooks, o id do evento do LiveKit; para o navegador, um UUID gerado no cliente. A chave única torna o reenvio inofensivo (`INSERT ... ON CONFLICT DO NOTHING`).

**`sessions`:** `id`, `identity`, `name`, `participant_sid` (única), `joined_at`, `left_at` (`NULL` = aberta), `end_reason` (`left`, `aborted`, `timeout`). A duração é `left_at - joined_at`; para sessão aberta, mostra-se "em andamento".

**`session_events`:** `id`, `session_id` (chave estrangeira), `type`, `occurred_at`, `detail` (JSON pequeno).

### Eventos aceitos

- **Do LiveKit** (só da sala `ROOM_NAME`; as outras são descartadas): `participant_joined`, `participant_left`, `participant_connection_aborted`. Os demais tipos são ignorados por ora.
- **Do navegador** (lista fixa; qualquer outro tipo é rejeitado com 400): `reconnecting`, `reconnected`, `connection_quality` (apenas mudanças), `media_error` (tipo: câmera ou microfone; motivo da falha), `device_changed` (tipo de dispositivo). Rótulos e ids de dispositivo **não** são enviados.

### O worker (regras de aplicação)

Cada evento é aplicado numa transação que também marca `processed_at`:

- `participant_joined`: cria a sessão (idempotente por `participant_sid`).
- `participant_left`: fecha a sessão com `end_reason = left`. Se a sessão não existir (chegou fora de ordem), cria-a já fechada usando o horário de entrada do próprio payload.
- `participant_connection_aborted`: fecha com `aborted`.
- Eventos do navegador: ligam-se à sessão **aberta mais recente** da mesma `identity`. Se ainda não houver sessão (o evento do navegador pode chegar antes do webhook), o evento permanece sem processar e é tentado de novo na varredura; depois de um limite de tentativas ou de idade, é gravado como órfão (`session_id` nulo) em vez de se perder.
- Um único worker por padrão, o que preserva a ordem por participante. Aumentar para vários workers exigiria distribuir por identidade (por hash) para manter essa ordem; fica como exercício opcional, não como requisito.

### Fila (channel)

- Channel com buffer (tamanho configurável). O handler faz um envio **não bloqueante**: se estiver cheio, segue sem enfileirar, porque o evento já está no banco e a varredura o pegará.
- A varredura periódica e a partida do servidor leem `events_raw WHERE processed_at IS NULL` e reenfileiram.

### Reaper e encerramento limpo

- O reaper (goroutine com `time.Ticker`) fecha sessões abertas com mais de `STALE_AFTER` (padrão 12 h), com `end_reason = timeout`.
- Ao receber SIGINT/SIGTERM: o servidor HTTP para de aceitar (`Shutdown`), o channel é fechado, o worker esvazia o que restou e as goroutines terminam; só então o banco fecha. Tudo guiado por `context` e `sync.WaitGroup`.

### Rotas novas

| Rota | Autenticação | Função |
|---|---|---|
| `POST /api/livekit/webhook` | assinatura do LiveKit (`ReceiveWebhookEvent`) | recebe webhooks; sem CORS |
| `POST /api/events` | `Authorization: Bearer <token da sala>`, validado com a API secret | recebe um lote (até 20) de eventos do navegador; limite por identidade |
| `POST /api/admin/login` | senha de administrador | devolve um token curto (1 h); limite de tentativas mais rígido que o da sala |
| `GET /api/admin/sessions` | token de administrador | lista paginada (mais recentes primeiro) |
| `GET /api/admin/sessions/{id}/events` | token de administrador | eventos de uma sessão |
| `GET /readyz` | nenhuma | 200 se o banco responde; `/healthz` continua só como "vivo" |

### Configuração nova

`DB_PATH` (padrão `./data/videocall.db`), `ADMIN_PASSWORD`, `ADMIN_JWT_SECRET`, `STALE_AFTER`, `QUEUE_SIZE`, `RETENTION_DAYS`. O `.env.example` e o README ganham essas variáveis e o passo de configurar o webhook no painel do LiveKit Cloud.

### Frontend

- Um hook no `RoomPage` assina os eventos da sala (`Reconnecting`, `Reconnected`, `ConnectionQualityChanged`, `MediaDevicesError`, `ActiveDeviceChanged`) e envia lotes para `/api/events` com `fetch` e `keepalive`. Falha ao enviar nunca atrapalha a chamada.
- Uma página `/admin`: login com a senha de administrador; lista de sessões (nome, entrada, saída, duração, motivo do fim, contadores de reconexões e erros); ao abrir uma sessão, a linha do tempo dos eventos. Visual segue o `theme.css` existente. O `App` hoje não tem roteador, então a escolha entre sala e admin pode ser feita pelo caminho da URL, sem biblioteca nova.

### Privacidade e retenção

Guardam-se apenas nome, identidade, horários e eventos. A retenção é de 90 dias (o reaper apaga o que for mais antigo). *Decisão do autor do design, pode ser ajustada.*

### Testes

- Handler do webhook com eventos assinados de teste: assinatura inválida, duplicata, sala errada.
- Worker contra um SQLite temporário: join, leave, leave antes do join, evento do navegador antes do join, órfão.
- **Recuperação:** gravar eventos sem processar, subir de novo, conferir que são aplicados uma vez.
- Channel cheio: o handler não bloqueia e a varredura recupera.
- Encerramento limpo: nenhuma goroutine vazada e nada perdido.
- Autenticação do admin e do `/api/events` (token inválido, expirado, de outra sala).
- Suíte inteira rodando com `-race`.

## Decisões do autor do design (podem ser revistas)

- Driver `modernc.org/sqlite` (sem cgo) por causa do Windows.
- Os eventos do navegador usam o mesmo token da sala como credencial; não existe um segredo novo para eles.
- Um worker por padrão, para preservar a ordem por participante.
- `STALE_AFTER` de 12 horas e retenção de 90 dias.
- Ids e rótulos de dispositivo não são enviados pelo navegador.
- O administrador fica em `/admin` no mesmo frontend, sem roteador novo.

## Fica para quem for construir

- Os campos exatos do payload do webhook do LiveKit (o id do evento, o horário de entrada do participante, o `sid`), que devem ser conferidos contra a biblioteca na versão em uso antes de escolher as colunas finais.
- Migrações do banco (formato e ferramenta; o mínimo é um `schema_version` e SQL embutido via `embed`).
- Tamanho do buffer, intervalos da varredura e do reaper e limites de tentativas dos eventos órfãos.
- Como o hook do frontend limita a frequência de `connection_quality`, que pode oscilar muito.
- Detalhes visuais da página de administrador.

## Depois

1. Fase 2: métricas Prometheus (`/metrics`) e, se quiser, Grafana local.
2. Fase 3 (opcional): Sentry no backend e no React.
3. Hospedagem num servidor sempre ligado, com um endereço HTTPS público para o webhook.
