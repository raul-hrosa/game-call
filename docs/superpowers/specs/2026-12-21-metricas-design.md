# Métricas Prometheus e pprof (design)

Data: 2026-12-21. Tamanho: projeto médio (pacote novo, instrumentação em seis pontos do backend, um segundo servidor HTTP interno). É a fase 2 do plano de observabilidade; a fase 1 (histórico de sessões, `slog`, `/readyz`) está na `main`.

## Intenção

O backend já recebe webhooks, grava eventos numa caixa de saída, aplica-os num worker e fecha sessões num reaper. Hoje só dá para saber como isso anda lendo logs ou o banco. O dono do projeto quer **medir** o servidor: ver, com números e ao longo do tempo, se os webhooks chegam, se a fila enche, se há eventos esperando ou órfãos, quantas pessoas estão online e quanto demora cada requisição. Quer também o `pprof` para investigar goroutines e memória.

O motivo é aprender observabilidade em Go. Por isso o desenho prioriza as práticas que um serviço Go de verdade usaria (registro próprio, injeção de dependência, coletor personalizado, testes de métricas), mesmo que a sala seja pequena.

## Objetivos

- Expor `/metrics` no formato Prometheus, com as métricas do projeto e as de runtime e processo de Go.
- Expor `pprof` (`/debug/pprof/*`) para goroutines, heap, CPU e trace.
- Medir o caminho do evento de ponta a ponta: chegada (webhook ou navegador), fila, aplicação no worker, estado do banco (pendentes, sessões abertas) e limpeza (reaper).
- Medir as requisições HTTP por rota, com baixa cardinalidade.
- Métricas e `pprof` ficam **fora da porta pública**.
- Testes que conferem os valores das métricas (não só que o endpoint responde).

## Fora de escopo (nesta fase)

- Servidor Prometheus, Grafana, painéis, `docker-compose` e alertas. O endpoint é consultado com `curl` ou por um Prometheus que o dono rodar depois.
- Sentry (fase 3), traces distribuídos (OpenTelemetry), exemplares.
- Autenticação no endpoint de métricas (a proteção é estar fora da porta pública).
- Hospedagem e a proteção do endpoint em produção (depende de onde o servidor rodar).

## Anti-objetivos

- `/metrics` ou `pprof` acessíveis pela porta pública ou pelo túnel do webhook: vazam detalhes internos e `pprof` pode derrubar o serviço.
- Rótulos com valores sem limite (caminho cru da URL, identidade, nome, id de sessão, IP): estouram a memória do Prometheus e vazam dados dos amigos.
- Métricas que mentem: contadores em memória que divergem do banco. O que existe no banco (pessoas online, pendentes) é lido do banco na hora da coleta.
- Instrumentação que quebra o fluxo: uma métrica nunca pode fazer um handler ou o worker falhar, e um componente sem `Metrics` configurado não pode dar `panic`.

## Restrições

- Backend Go 1.26, `github.com/prometheus/client_golang` (hoje dependência indireta, trazida pelo LiveKit; passa a direta).
- O servidor público atende o webhook do LiveKit pela internet (túnel em desenvolvimento). Qualquer coisa nessa porta é pública.
- SQLite com uma conexão: consultas feitas na coleta competem com o worker; devem ser rápidas e ter timeout.
- Rótulos precisam ter cardinalidade conhecida e pequena.
- Segue o estilo do backend: pacotes pequenos em `internal/`, testes ao lado, `slog` para logs.

## Abordagens consideradas

1. **A. Pacote `metrics` com uma struct injetada.** `metrics.New(reg)` cria tudo num registro próprio; handlers, worker, fila e reaper recebem a struct pelo construtor. Sem estado global, testável com registro por teste. Custo: muda as assinaturas de vários construtores e os testes que os chamam.
2. **B. Variáveis globais com `promauto`.** Quase não muda assinatura, mas usa o registro global: testes se contaminam e registrar duas vezes dá `panic`. É o estilo que se desencoraja.
3. **C. Só um middleware HTTP e `GaugeFunc`s sobre o banco.** O menor, mas não enxerga o worker, a fila nem os órfãos, que são o que mais interessa e o que mais ensina.

**Escolhida: A**, pelo dono do projeto.

## Design

### Pacote `internal/metrics`

`metrics.New(reg prometheus.Registerer) *Metrics` cria todas as métricas com `promauto.With(reg)`. `metrics.Discard() *Metrics` devolve um conjunto não registrado em lugar nenhum, para testes e componentes sem configuração: **todo componente que recebe `*Metrics` usa `Discard()` quando o campo é nulo**, de modo que nada dá `panic` por falta de métricas.

O registro é próprio (`prometheus.NewRegistry()`, nunca o global) e recebe também `collectors.NewGoCollector()` e `collectors.NewProcessCollector(...)`.

Prefixo `videocall_` em todas as métricas do projeto. Tempos em segundos; contadores terminam em `_total`.

### Métricas

| Nome | Tipo | Rótulos | O que mede |
|---|---|---|---|
| `videocall_http_requests_total` | contador | `route`, `method`, `code` | requisições atendidas |
| `videocall_http_request_duration_seconds` | histograma | `route` | duração das requisições |
| `videocall_webhook_events_total` | contador | `type`, `result` | webhooks do LiveKit: `stored`, `duplicate`, `ignored`, `rejected` |
| `videocall_browser_events_total` | contador | `type`, `result` | eventos do navegador: `stored`, `duplicate` |
| `videocall_browser_batches_rejected_total` | contador | `reason` | lotes recusados: `auth`, `rate_limited`, `invalid` |
| `videocall_events_applied_total` | contador | `type`, `result` | worker: `applied`, `waiting`, `orphaned`, `ignored`, `error` |
| `videocall_event_apply_duration_seconds` | histograma | (nenhum) | tempo de aplicar um evento |
| `videocall_queue_depth` | medidor (`GaugeFunc`) | (nenhum) | ids na fila agora |
| `videocall_queue_full_total` | contador (`CounterFunc`) | (nenhum) | envios recusados por fila cheia |
| `videocall_outbox_pending` | medidor | (nenhum) | eventos sem `processed_at` |
| `videocall_outbox_oldest_pending_age_seconds` | medidor | (nenhum) | idade do evento pendente mais antigo (0 se não houver) |
| `videocall_sessions_open` | medidor | (nenhum) | sessões abertas agora (pessoas online) |
| `videocall_sessions_timed_out_total` | contador | (nenhum) | sessões fechadas pelo reaper por timeout |
| `videocall_purged_sessions_total` | contador | (nenhum) | sessões apagadas pela retenção |
| `videocall_admin_logins_total` | contador | `result` | logins do admin: `success`, `failure` |
| `videocall_db_stats_errors_total` | contador | (nenhum) | falhas ao consultar o banco na coleta |

**Cardinalidade.** `route` é o padrão do mux (por exemplo `/api/admin/sessions/{id}/events`), **nunca** o caminho cru; sem padrão vira `unmatched`. `method` fora de uma lista conhecida vira `other`. `type` vale um dos tipos conhecidos de evento, senão `other`. Nenhum rótulo leva identidade, nome, sessão, IP ou token.

### Coletor do banco

`pendentes`, `idade do mais antigo` e `sessões abertas` vêm de **um coletor personalizado** (`prometheus.Collector` com `Describe` e `Collect`) que faz uma única consulta com timeout de 2 s a cada coleta, por um método novo `Store.Stats(ctx) (Stats, error)`. Se a consulta falha, o coletor não emite essas amostras e soma em `videocall_db_stats_errors_total`: falta de dado, nunca dado inventado.

### Fila

`worker.Queue` ganha `Len() int` e `FullCount() uint64` (contador atômico incrementado quando `Enqueue` devolve `false` por estar cheia, não por estar fechada). A métrica lê esses valores; a fila não conhece o Prometheus.

### Pontos de instrumentação

- **Middleware HTTP** (`metrics.HTTP(m, next)`): no mesmo nível do `Logging`, mede cada requisição; lê o padrão do mux depois que o handler roda.
- **Webhook e eventos do navegador** (`ingest`): contam por tipo e resultado e os lotes recusados por motivo.
- **Worker** (`worker.Processor`): resultado de cada `Apply` e a duração.
- **Reaper**: soma os fechamentos por timeout e as sessões apagadas.
- **Admin**: sucesso e falha do login.
- Os construtores e structs afetados ganham um campo ou parâmetro `*metrics.Metrics`; nulo significa `Discard()`.

### Servidor interno (métricas e pprof)

- Um segundo `http.Server`, em `METRICS_ADDR` (padrão `127.0.0.1:9090`; o valor `off` o desliga).
- Rotas: `GET /metrics` (`promhttp.HandlerFor` sobre o registro próprio) e `/debug/pprof/` com `cmdline`, `profile`, `symbol` e `trace`, registradas **explicitamente** num `ServeMux` próprio. O pacote `net/http/pprof` não pode registrar nada no mux público nem no `DefaultServeMux` exposto.
- Timeouts próprios, com `WriteTimeout` maior que 30 s para o perfil de CPU.
- Se o endereço não for de loopback, o servidor sobe mesmo assim mas registra um aviso (`slog.Warn`) dizendo que métricas e `pprof` estão expostos.
- Sobe e para junto com o servidor principal (mesma ordem de encerramento); falha ao abrir a porta de métricas não derruba o servidor principal, só registra o erro.

### Configuração

`METRICS_ADDR` (padrão `127.0.0.1:9090`, `off` desliga). Entra no `.env.example` e no README, com um exemplo de `curl` e de `go tool pprof`.

### Testes

- **Registro de cada métrica:** com um registro por teste e `prometheus/testutil`, cada ponto de instrumentação incrementa a métrica certa com os rótulos certos (webhook `stored` e `duplicate`, evento do navegador, `applied`/`waiting`/`orphaned`, login, reaper).
- **Cardinalidade:** cem caminhos diferentes não conhecidos geram uma só série (`unmatched`); métodos estranhos viram `other`; nenhuma amostra tem rótulo com nome, identidade ou token.
- **Coletor do banco:** com um SQLite real, `pendentes`, `idade` e `sessões abertas` batem com o que foi inserido; com o banco fechado, não emite amostras e conta o erro.
- **Fila:** `Len` e `FullCount` corretos, e fila fechada não conta como cheia.
- **Servidor interno:** `/metrics` devolve 200 com `videocall_` e `go_goroutines`; `/debug/pprof/` devolve 200; o mux **público não** serve `/metrics` nem `/debug/pprof` (404).
- **Ausência de `panic`:** componentes com `Metrics` nulo funcionam.
- **Encerramento e porta ocupada:** o servidor interno para com o principal; porta ocupada não derruba o principal.
- Suíte inteira com `-race`.

## Decisões do autor do design (podem ser revistas)

- Prefixo `videocall_` e a lista de métricas e rótulos da tabela.
- Porta padrão `127.0.0.1:9090`, valor `off` para desligar, e aviso (não erro) fora do loopback.
- Coletor personalizado para as três estatísticas do banco, em vez de três `GaugeFunc` (uma consulta por coleta).
- `route` pelo padrão do mux, `unmatched` quando não há padrão.
- A fila expõe `Len` e `FullCount` e não conhece o Prometheus.
- Falha de consulta no banco omite as amostras em vez de emitir zero.

## Fica para quem for construir

- Conferir que `r.Pattern` está preenchido para o middleware externo depois que o mux roda (na versão de Go em uso), e como obtê-lo se não estiver.
- Buckets dos histogramas: o padrão para HTTP; buckets menores (da ordem de 1 ms a 1 s) para a duração de aplicar um evento.
- Textos de ajuda (`Help`) de cada métrica e a ordem exata dos rótulos.
- Como contar `ignored` e `error` no worker sem espalhar `switch`es pelo `Apply`.
- Comportamento no Windows do bind em `127.0.0.1` e do `pprof`.

## Depois

1. Fase 3 (opcional): Sentry no backend e no React.
2. Painel Grafana e servidor Prometheus locais (`docker-compose`), se o dono quiser ver gráficos.
3. Hospedagem num servidor sempre ligado, com HTTPS público para o webhook e as métricas protegidas.
