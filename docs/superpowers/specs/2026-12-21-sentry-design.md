# Sentry: erros e quebras no backend e no React (design)

Data: 2026-12-21. Tamanho: projeto médio (pacote novo no backend, ligação em `main.go`, SDK novo no frontend). É a fase 3 do plano de observabilidade; a fase 1 (histórico de sessões, `slog`, `/readyz`) e a fase 2 (métricas Prometheus e `pprof`) estão na `main`.

## Intenção

Hoje, se o servidor quebrar às 3h da manhã, ninguém fica sabendo: o erro só existe numa linha de log de um processo que ninguém está olhando. O dono do projeto quer **ser avisado por e-mail quando algo quebrar**, com o erro, o lugar do código e o contexto, sem montar infraestrutura. O Sentry (serviço externo, plano gratuito) cumpre esse papel. Ele não substitui as métricas (que mostram tendência) nem a lista de administrador (que mostra o histórico do produto).

O nível escolhido é "quebras e erros internos": *panics* e respostas 500 no backend e no React, **mais todo erro que o servidor já registra no `slog` em nível `Error`** (falha de banco, worker, reaper, encerramento). Assim um servidor "vivo, mas parado" também avisa, não só o que derruba o processo.

O motivo de fundo continua sendo aprender Go: a parte central do backend é um `slog.Handler` próprio, que ensina a interface (`Handle`, `WithAttrs`, `WithGroup`) e como embrulhar outro handler.

## Objetivos

- Todo registro `slog` de nível `Error` vira um evento no Sentry, sem mudar os pontos de chamada atuais, e continua saindo normalmente no log.
- *Panics* em requisições HTTP e nas goroutines de segundo plano (worker e reaper) são capturados, enviados e relançados: o comportamento de hoje (conexão fechada na requisição; processo cai no segundo plano) não muda.
- Erros não tratados do React (exceções, promessas rejeitadas, erro de renderização) são capturados, com uma tela de erro simples no lugar da página quebrada.
- **Sem DSN, sem Sentry:** o endereço do projeto vem de variável de ambiente; vazio deixa tudo desligado, sem custo e sem tráfego. Rodar local e rodar os testes nunca manda nada para fora.
- Privacidade explícita nos dois lados, sem depender do padrão do SDK.
- Testes com transporte falso, que conferem exatamente o que seria enviado.

## Fora de escopo (nesta fase)

- Tracing de performance, profiling e métricas no Sentry (o Prometheus cobre).
- Gravação de sessão (*Session Replay*): é um app de videochamada, e gravar a tela dos amigos está fora de questão.
- Envio de *logs* ao Sentry (o handler pronto do `sentry-go` para `slog` manda logs, não eventos, e não dispara o e-mail).
- Upload de *source maps* do frontend (precisa de token de autenticação do Sentry e de um passo de build; fica como melhoria, com o aviso de que as pilhas do React em produção aparecem minificadas).
- Regras de alerta além do e-mail padrão do Sentry para issues novas.
- Sentry no servidor interno de métricas e `pprof`.
- Hospedagem, e o que fazer com o DSN em produção (depende de onde o servidor rodar).

## Anti-objetivos

- Vazar dados dos amigos para um serviço externo: nome, identidade, id de sessão, senhas, tokens, cabeçalhos `Authorization`, corpos de requisição, IP.
- Uma tempestade de eventos: um `/readyz` com o banco fora, chamado a cada poucos segundos, não pode gerar milhares de eventos nem esgotar a cota gratuita.
- O Sentry quebrar o que já funciona: ele nunca pode fazer um handler, o worker ou o `slog` falhar, e um erro do próprio Sentry (rede fora, DSN inválido) vira no máximo uma linha de log.
- Estragar as métricas da fase 2: o middleware do Sentry troca a requisição por uma cópia (`r.WithContext`), e o middleware de métricas lê `r.Pattern` depois que o mux roda. Se a ordem estiver errada, todas as rotas viram `unmatched`.

## Constraints

- Backend Go 1.26. O `sentry-go` ainda não está no `go.mod`; a versão estável precisa ser fixada (a documentação mais recente mostra uma API baseada em contexto, diferente da estável).
- Frontend: `@sentry/react` ainda não está no `package.json`. Atenção: na documentação, a v10 não coleta dados pessoais por padrão e a v11 passa a coletar. Fixar a versão e configurar a privacidade explicitamente.
- Serviço externo com cota gratuita e escolha de região no cadastro; o dono cria a conta e o projeto e fornece o DSN. A cota atual deve ser conferida no cadastro.
- Segue o estilo do projeto: pacotes pequenos em `internal/`, testes ao lado, mensagens em português.

## Approaches

O frontend tem um caminho só: `@sentry/react` iniciado no `main.tsx`, `ErrorBoundary` em volta do `App` e um `beforeSend` que limpa o evento. A decisão de como construir foi só no backend, para capturar os erros internos:

- **A. `slog.Handler` próprio que embrulha o handler JSON (escolhida pelo dono).** Todo registro de nível `Error` vira evento; os pontos de chamada existentes (12 `log.Error` e `log.Warn`) não mudam e os futuros já ficam cobertos. Custo: a limpeza dos atributos precisa de cuidado.
- B. Chamadas explícitas de `sentry.CaptureException` ao lado de cada `log.Error`. Mais simples, mas fácil de esquecer um ponto e espalhado pelo código.
- C. O handler pronto do `sentry-go` para `slog`. Descartada: ele envia logs, que não viram issue nem disparam e-mail.

## Desenho

### Backend: pacote `internal/errtrack`

Reúne tudo que toca o SDK, para o resto do código não importar `sentry-go`.

- **Iniciar.** Uma função recebe DSN, ambiente e versão e devolve um `flush()` e se ficou ligado. DSN vazio: não inicia nada e devolve um `flush` que não faz nada. DSN inválido: registra um erro no log e segue desligado (o servidor não pode deixar de subir por causa do Sentry).
- **O handler de `slog`.** Embrulha um `slog.Handler` interno (o JSON de hoje): tudo é repassado a ele, sem mudança. Para registros de nível `Error` ou acima, cria também um evento no Sentry com:
  - mensagem = a mensagem do log (são constantes em português, o que dá um agrupamento bom no Sentry);
  - nível `error`;
  - se algum atributo for um valor `error`, ele vira a exceção do evento;
  - **os demais atributos só passam se a chave estiver numa lista permitida** (`err`, `type`, `raw_id`, `addr`, `count`, `db`); o resto é descartado, para um atributo novo no futuro nunca vazar sem decisão consciente.
  - `WithAttrs` e `WithGroup` precisam funcionar como na interface (os atributos de um `log.With(...)` entram no evento depois do mesmo filtro).
- **Limite local.** A mesma mensagem não gera mais de um evento por minuto; o evento seguinte informa quantos foram suprimidos. Protege a cota e o Sentry de uma sonda `/readyz` em laço.
- **Panics em requisições.** O middleware de `net/http` do `sentry-go` fica **por fora** de todos os outros (inclusive do de métricas e do de logs), e o comportamento do servidor HTTP continua o padrão (o *panic* é relançado, a conexão fecha e o processo segue).
- **Panics em segundo plano.** As goroutines do worker e do reaper ganham uma proteção que captura o *panic*, espera o envio (com limite de tempo) e o relança. O processo cai como hoje, mas com o aviso enviado.
- **Encerramento.** `flush` com limite de 2 s antes de sair: no encerramento normal e antes de cada `os.Exit(1)` depois de a configuração carregar (por exemplo "abrir banco"). Um erro de configuração (antes de ter o DSN) não é enviado.
- **Limpeza do evento.** Antes de enviar, um `BeforeSend` remove cabeçalhos de autorização e cookies, corpo e query da requisição, e qualquer dado de usuário. Sem IP, sem identidade, `SendDefaultPII` desligado. O nome do servidor é fixo (não o nome da máquina).

### Configuração

`SENTRY_DSN` (opcional; vazio = desligado) e `SENTRY_ENVIRONMENT` (padrão `development`). A versão (*release*) vem do `runtime/debug.ReadBuildInfo` (revisão do git) quando houver. Entram em `config.Config`, no `.env.example` e no README. O DSN é tratado como segredo de configuração (nunca em log).

### Frontend

- `VITE_SENTRY_DSN` (opcional). Sem ele, o SDK nem é iniciado.
- Iniciado antes de renderizar o `App`, com ambiente vindo de `import.meta.env.MODE`, sem tracing e sem replay.
- `ErrorBoundary` em volta do `App`, com uma tela simples ("Algo deu errado. Recarregue a página.") no mesmo estilo do tema.
- `beforeSend` que remove query e fragmento da URL, dados de usuário e qualquer texto digitado; nada de nome, senha ou token. As migalhas de pão (*breadcrumbs*) de console e de clique ficam desligadas, porque o app imprime erros com texto de usuário.
- Os erros de conexão do LiveKit (`onError` no `RoomPage`) hoje só vão para o console; passam a ser capturados também, já que são a falha mais provável para os amigos. Erros de dispositivo continuam indo só para o histórico (`/api/events`), sem duplicar no Sentry.

### Testes

- Handler: nível `Info` e `Warn` não geram evento; `Error` gera, com mensagem e exceção certas; atributo fora da lista permitida nunca aparece; limite de um evento por minuto com contagem de suprimidos; `WithAttrs` e `WithGroup` mantêm o filtro; sem DSN o handler só repassa; falha do SDK não derruba o `slog`. Usa um transporte falso do SDK.
- Middleware: um *panic* numa rota gera evento e a resposta continua sendo a de antes; evento sem cabeçalho `Authorization`, sem corpo e sem query.
- **Ordem com as métricas:** com o Sentry ligado, a série `videocall_http_requests_total` continua usando o padrão da rota (não `unmatched`).
- Segundo plano: *panic* no worker e no reaper é capturado e relançado.
- Frontend: sem DSN o SDK não inicia; o `beforeSend` remove o que deve; o `ErrorBoundary` mostra a tela de erro quando um filho lança.
- Verificação manual documentada no README: com um DSN de teste, forçar um erro (por exemplo `DB_PATH` apontando para um caminho inválido gera "abrir banco") e conferir que o evento e o e-mail chegam, sem nome nem identidade.

## Decisões minhas, para conferir

1. O pacote se chama `internal/errtrack`.
2. Lista permitida de atributos: `err`, `type`, `raw_id`, `addr`, `count`, `db`.
3. Limite local de um evento por minuto por mensagem.
4. *Panics* em segundo plano são relançados depois do envio (o processo cai como hoje).
5. Erro de configuração, que acontece antes de o DSN existir, não é enviado.
6. Sem *source maps* nesta fase.
7. Os erros de conexão do LiveKit passam a ir ao Sentry; os de dispositivo não.

## Fica para quem for construir

- Fixar a versão estável do `sentry-go` e conferir a API real (contexto, `sentryhttp`, `Repanic`, `WaitForDelivery`, transporte falso para testes).
- Fixar a major do `@sentry/react` e conferir os padrões de coleta de dados; como desligar as migalhas de pão de console e de clique; confirmar o `reactErrorHandler` do React 19, se for útil.
- Como mapear um atributo `error` do `slog` para a exceção do evento e manter o agrupamento estável.
- A cota e a região do plano gratuito, no momento do cadastro.
