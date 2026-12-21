# Reconciliação de sessões com o LiveKit — design

## Intenção e por quê

O histórico de sessões depende dos webhooks `participant_left` do LiveKit. Num teste real (2026-12-21) o backend ficou fora do ar por cerca de 80 s: o LiveKit tentou entregar três vezes em ~50 s, desistiu, e duas sessões ficaram **abertas para sempre** no banco com a sala já vazia. Hoje a única proteção é o reaper, que só as fecha depois de 12 h (`STALE_AFTER`) como `timeout`, com `left_at = agora`, o que infla a duração para 12 h.

Esta feature faz o backend **perguntar ao LiveKit quem está na sala** (`ListParticipants`) e fechar as sessões cujas pessoas já saíram, com um horário de saída estimado e marcado como tal. O objetivo secundário, e declarado, é o aprendizado de Go: usar o SDK de servidor do LiveKit, escrever uma goroutine com `time.Ticker` e `context` que depende da rede, e tratar a falha dessa dependência sem estragar dados.

## Objetivos

- Sessões presas por webhook perdido fecham em minutos, não em 12 h.
- A saída reconciliada usa o **horário do último evento conhecido** da sessão (ou a hora de entrada, se não houver evento) e fica marcada como **estimada** (`end_reason = 'reconciled'`), para o admin saber que o número é aproximado.
- Uma falha do LiveKit **nunca** fecha nada.

## Não objetivos

- O sentido contrário (pessoa na sala sem sessão no banco, por `participant_joined` perdido) **não** entra: exigiria criar sessões a partir de um estado, sem horário de entrada confiável.
- Não substitui os webhooks: eles continuam sendo a fonte do horário exato. Não substitui o reaper: ele segue como rede de proteção.
- Sem moderação (expulsar, mutar), sem listar participantes na tela, sem várias salas.
- Sem nova tabela e sem migração: usa o que existe.

## Antiobjetivos (seria falha mesmo que "funcione")

- Fechar a sessão de quem está na sala (resposta vazia ou parcial do LiveKit tratada como verdade).
- Sobrescrever um `participant_left` real que chegou do webhook com um horário estimado.
- Fechar uma sessão cujo `participant_left` ainda está na caixa de saída sem processar.
- Mandar o segredo do LiveKit, identidades ou nomes para log, métrica ou Sentry.

## Abordagens consideradas

- **A. Estender o reaper.** Menor mudança, mas o reaper passaria a ter dois motivos para mudar e um só intervalo para os dois.
- **B. Goroutine nova, `Reconciler`.** Responsabilidade única, intervalo e métricas próprios, testável sozinha. **Escolhida.**
- **C. Só na subida.** Resolve a queda do backend, mas não o webhook perdido com o servidor no ar.

## Desenho

### Componente

Pacote novo `backend/internal/reconcile`, com dois arquivos de código:

- `Reconciler` (struct): `Store *store.Store`, `Roster Roster`, `Every time.Duration`, `Grace time.Duration`, `Now func() time.Time`, `Log *slog.Logger`, `Metrics *metrics.Metrics` (nulo = sem métricas).
- `Roster` (interface definida no pacote que a consome): `Identities(ctx context.Context) ([]string, error)`, que devolve as identidades presentes na sala configurada.
- `NewLiveKitRoster(url, apiKey, secret, room string) Roster`: a implementação real, com `lksdk.NewRoomServiceClient` e `ListParticipants`. **Todo o contato com o SDK fica neste arquivo**, como no `errtrack`.

`Reconciler.Once(ctx) error` faz uma passada; `Reconciler.Run(ctx)` chama `Once` agora e a cada `Every` até `ctx` ser cancelado, com `defer errtrack.RecoverAndRepanic()` no topo, como o reaper.

### Uma passada (`Once`)

1. Chama `Roster.Identities` com timeout de 10 s. **Se der erro, a passada termina sem fechar nada**: conta `result="error"`, registra um `Warn` (com `err`) e devolve o erro.
2. Pede ao store as sessões abertas que cumprem **todas** estas condições:
   - `joined_at` anterior a `agora − Grace` (carência de 2 min, para não fechar quem acabou de entrar e ainda não aparece na lista);
   - a identidade **não** está na lista devolvida pelo LiveKit;
   - **não existe** evento bruto não processado (`events_raw.processed_at IS NULL`) daquela identidade, para um `participant_left` ainda na fila vencer a estimativa.
3. Para cada uma, calcula `leftAt = MAX(joined_at, último session_events.occurred_at da sessão)` e a fecha com `end_reason = 'reconciled'`, **somente se ainda estiver aberta** (`WHERE left_at IS NULL`), na mesma transação. Um `participant_left` real que chegar depois não é sobrescrito, e um que chegou antes não é desfeito.
4. Soma as fechadas na métrica e registra um `Info` com a quantidade (sem identidades).

A comparação é por `identity`, que é o que a tabela `sessions` já guarda e o que o `ListParticipants` devolve.

### Store

Dois métodos novos em `internal/store`:

- `ListReconcilable(ctx, joinedBefore time.Time, present []string) ([]ReconcilableSession, error)`: devolve `{ID, Identity, JoinedAt, LastEventAt}` das sessões que cumprem as condições do passo 2. A lista `present` pode ser longa de forma ilimitada em teoria; na prática é uma sala de amigos. Montar o `NOT IN` com parâmetros.
- `CloseReconciled(ctx, id int64, leftAt time.Time) (closed bool, err error)`: `UPDATE ... SET left_at, end_reason='reconciled' WHERE id = ? AND left_at IS NULL`; devolve se alterou uma linha.

### Configuração

- `RECONCILE_EVERY`: padrão `5m`; o valor `off` desliga a reconciliação (o servidor segue normal e o reaper continua). Valor inválido é erro de configuração, como as demais.
- A carência (2 min) e o timeout da chamada (10 s) são constantes no pacote, não configuração.
- As credenciais do LiveKit já são obrigatórias, então não há estado "sem credencial".

### Métricas

Três métricas novas no pacote `metrics`, no padrão atual (struct injetada, nula-segura):

- `videocall_reconcile_runs_total{result="ok|error"}`
- `videocall_reconcile_sessions_closed_total`
- `videocall_reconcile_last_success_timestamp_seconds` (gauge): permite alertar se a reconciliação parar de funcionar.

### Frontend

- O rótulo `reconciled` aparece como **"Saiu (estimado)"** na coluna de fim da tabela do admin, e o tipo de `endReason` em `api.ts` ganha esse valor.
- Sem outras mudanças de tela.

### Ligação no `main`

O `Reconciler` roda junto do worker e do reaper, no mesmo `WaitGroup`, e para com o mesmo `ctx` no encerramento. Se `RECONCILE_EVERY=off`, não é criado.

## Testes que provam o comportamento

Com um `Roster` falso e um relógio controlado:

- sessão cuja identidade está na lista: continua aberta;
- sessão ausente da lista e fora da carência: fecha como `reconciled`, com `left_at` igual ao último evento (e, sem eventos, igual a `joined_at`);
- sessão ausente da lista mas dentro da carência: continua aberta;
- `Roster` com erro: nada fecha, o resultado é `error`, `last_success` não avança;
- identidade com evento bruto não processado: não é reconciliada;
- uma sessão já fechada por `participant_left` não é alterada;
- dois `Once` seguidos não fecham duas vezes;
- `Run` roda uma vez de imediato, repete a cada `Every` e para ao cancelar o `ctx`;
- `RECONCILE_EVERY` na configuração: padrão, `off`, valor válido e valor inválido;
- o `Roster` real é testado contra um servidor HTTP falso (`httptest`) que fala o protocolo do `ListParticipants`, sem rede externa.

## Fica para quem for construir

- Fixar a versão estável de `github.com/livekit/server-sdk-go/v2` e conferir a API com `go doc` (o nome do pacote, `ListParticipantsRequest{Room}`, o formato do cliente twirp para o teste com `httptest`).
- **Verificar como o LiveKit responde para uma sala inexistente** (lista vazia ou erro `not_found`). Nos dois casos a sala está vazia, então `not_found` deve contar como lista vazia; qualquer outro erro conta como falha e não fecha nada.
- Confirmar que o `LIVEKIT_URL` em `wss://` é aceito pelo cliente (a documentação diz que é normalizado para `https://`).
- Conferir que `errtrack` não recebe nenhum atributo novo: o `Warn` usa só `err`.
