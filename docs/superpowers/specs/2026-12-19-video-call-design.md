# Video Call: sala única de vídeo e tela (design)

Data: 2026-12-19. Tamanho: projeto pequeno (versão de teste com amigos).

## Intenção

Reproduzir o comportamento de um canal de voz do Discord com vídeo: um grupo de amigos joga junto, conversa por áudio e compartilha a tela, e outras pessoas podem entrar só para assistir. O motivo é que o Discord deixou de atender esse uso. Nesta etapa o objetivo é validar a experiência com os amigos, não lançar um produto.

## Objetivos

- Uma única sala fixa, sempre disponível, onde qualquer pessoa com a senha entra e sai quando quiser.
- Áudio e vídeo entre todos que estão na sala.
- Escolha de microfone, saída de áudio e câmera, antes de entrar e durante a chamada.
- Entrar com a câmera desligada; ligar e desligar microfone e câmera a qualquer momento.
- Compartilhar a tela (com áudio quando o navegador permitir), com a tela em destaque para quem assiste.
- Lista de participantes com indicação de quem fala, quem está mutado e quem compartilha.

## Fora de escopo (nesta etapa)

- Várias salas, criação de salas, convites por link.
- Contas, login, banco de dados, histórico.
- Chat de texto, gravação, reações, mobile nativo.
- Papel separado de espectador (todo mundo tem as mesmas permissões).

## Anti-objetivo

Qualquer pessoa desconhecida conseguir entrar e gastar a cota do LiveKit Cloud. Por isso existe a senha compartilhada.

## Restrições

- Servidor de mídia: LiveKit Cloud (plano gratuito). Não há servidor de mídia próprio.
- Backend em Go; chaves do LiveKit só em variáveis de ambiente, nunca no frontend.
- Usuários em navegador desktop moderno (Chrome/Edge). Compartilhar áudio da tela depende do navegador.

## Abordagens consideradas

1. **Interface pronta do LiveKit (`VideoConference`).** Rápida, mas visual genérico e pouco personalizável.
2. **Interface própria** com `@livekit/components-react` e os hooks do `livekit-client`. Mais trabalho, resultado sob medida.
3. **Começar pela 1 e migrar para a 2.** Valida rápido com os amigos e só depois investe no visual. O backend é idêntico nos dois casos.

**Escolhida: 3**, pelo dono do projeto.

## Design

### Backend (Go)

- Um endpoint `POST /api/token` com `{ "name": string, "password": string }`.
- Compara a senha com `ROOM_PASSWORD` (comparação em tempo constante). Se errada, responde 401.
- Se correta, gera um token de acesso (`livekit/server-sdk-go`, pacote `auth`) para a sala fixa `ROOM_NAME`, com identidade única (nome + sufixo curto aleatório) e permissões completas: entrar, publicar (áudio, vídeo, tela) e assinar.
- Resposta: `{ "token": string, "url": string }` (URL do projeto no LiveKit Cloud).
- Configuração por ambiente: `LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`, `ROOM_NAME`, `ROOM_PASSWORD`, `PORT`, `ALLOWED_ORIGIN`.
- CORS restrito à origem do frontend. Limitação simples de tentativas por IP no endpoint.

### Frontend (React + Vite + TypeScript)

Três telas, mostradas no mockup:

1. **Entrada.** Nome, senha, escolha de microfone, saída de áudio e câmera, prévia da câmera, medidor do microfone e opção "Entrar com a câmera desligada".
2. **Sala com tela compartilhada.** A tela compartilhada ocupa a área principal. Abaixo ficam os participantes em blocos pequenos (câmera ou avatar com a inicial). À direita, a lista "Na sala". Embaixo, a barra de controles: microfone, câmera (cada um com seta para escolher dispositivo), compartilhar tela e sair.
3. **Sala só conversa.** Grade com todos os participantes; quem fala ganha um anel destacado. O menu de dispositivos abre acima do botão do microfone.

Etapa A (primeiro): `VideoConference`/componentes prontos do LiveKit com o tema escuro. Etapa B (depois do primeiro teste real): layout próprio conforme o mockup.

### Comportamentos importantes

- Trocar de dispositivo durante a chamada sem sair da sala.
- Quando alguém começa a compartilhar a tela, a sala passa para o layout 2; quando para, volta ao layout 3.
- Reconexão automática do LiveKit; aviso visível se a conexão cair.
- Espectador é só alguém que entra com microfone e câmera desligados.

## Fica para quem for construir

- Estrutura de pastas e ferramentas de build/deploy (sugestão: backend e frontend no mesmo repositório).
- Onde hospedar (qualquer serviço que sirva um binário Go e arquivos estáticos).
- Qualidade do compartilhamento (resolução, taxa de quadros, bitrate) e ajuste fino depois de testar com jogos de verdade.
- Detalhes visuais finos; o mockup é a referência, não a especificação pixel a pixel.

## Pontos a decidir só se virarem problema

- Papel separado de espectador (token sem publicação) e segundo código de acesso.
- Várias salas.
