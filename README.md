# Video Call: sala única de vídeo e tela

Uma sala fixa, protegida por senha, onde os amigos conversam por áudio e vídeo e compartilham a tela. Usa o LiveKit Cloud para a mídia; o backend em Go só emite os tokens de acesso.

- `backend/`: servidor Go (`POST /api/token`).
- `web/`: frontend React + Vite + TypeScript.
- `docs/superpowers/`: design e plano de implementação.

## Pré-requisitos

- Um projeto no [LiveKit Cloud](https://cloud.livekit.io) (plano gratuito). Em **Settings → Keys**, pegue a URL (`wss://…livekit.cloud`), a API Key e o API Secret.
- Go 1.26+ **ou** Docker, para o backend.
- Node 20+, para o frontend.

## Configurar

```bash
cd backend
cp .env.example .env     # preencha LIVEKIT_URL, LIVEKIT_API_KEY, LIVEKIT_API_SECRET e ROOM_PASSWORD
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

Abra http://localhost:5173, digite a senha e seu nome, escolha os dispositivos e entre.

## Histórico de sessões (administrador)

O backend guarda quem entrou, quando e por quanto tempo, e eventos da chamada (reconexão, erro e troca de dispositivo), num SQLite local (`DB_PATH`, padrão `backend/data/videocall.db`). A lista fica em `/admin`, protegida por uma senha de administrador separada da senha da sala.

Variáveis novas no `backend/.env` (veja `.env.example`): `ADMIN_PASSWORD`, `ADMIN_JWT_SECRET` (32 caracteres ou mais) e, opcionais, `DB_PATH`, `STALE_AFTER` (sessão aberta além disso vira "timeout", padrão 12h), `QUEUE_SIZE`, `RETENTION_DAYS` (padrão 90).

**Webhook do LiveKit.** Para registrar entradas e saídas o LiveKit Cloud precisa alcançar o seu servidor. No painel do projeto, em **Settings → Webhooks**, cadastre `https://<endereço público>/api/livekit/webhook`. Em desenvolvimento use um túnel para a porta 8080 (por exemplo `cloudflared tunnel --url http://localhost:8080` ou `ngrok http 8080`). Sem o webhook o histórico fica vazio.

**Como funciona.** O webhook (e os eventos do navegador em `POST /api/events`) são gravados no banco antes de responder; um worker os aplica às sessões e, se o servidor cair, retoma do que ficou pendente ao subir de novo. `GET /readyz` confere o banco; `GET /healthz` só diz que o processo está vivo.

**Checklist manual do histórico** (com o webhook cadastrado e o backend/túnel no ar):

1. Entre com duas janelas (uma anônima) e abra `/admin`: as duas sessões aparecem "em andamento".
2. Saia de uma janela: a sessão ganha saída, duração e motivo "Saiu".
3. Desligue a rede de uma janela por alguns segundos e religue: a sessão mostra "Conexão caiu" e "Conexão voltou" na linha do tempo e o contador de reconexões sobe.
4. Entre negando a permissão da câmera: aparece "Erro de câmera: permissão negada".
5. Troque de microfone durante a chamada: aparece "Trocou de microfone".
6. Feche a aba de forma brusca: a sessão termina (como "Saiu" ou "Conexão caiu").
7. Com uma sessão em andamento, mate o backend (`Ctrl+C` e também encerramento forçado), suba de novo: nada some nem se repete. Uma sessão cujo aviso de saída se perdeu fecha sozinha como "Sem aviso de saída" depois de `STALE_AFTER`.

## Testes

```bash
cd backend && go test ./...
cd web && npm test
```

## Produção

Rode o backend com as variáveis do `.env.example` definidas no ambiente (`ALLOWED_ORIGIN` = endereço do frontend) e gere o frontend com `VITE_API_URL=https://endereco-do-backend npm run build`. A pasta `web/dist` pode ser servida por qualquer hospedagem estática. Para os amigos acessarem de fora, o frontend precisa ser servido por HTTPS (o navegador só libera câmera, microfone e compartilhamento de tela em HTTPS ou localhost).

## Checklist de teste manual (duas janelas, uma anônima)

1. Entrar com senha errada mostra o erro; com a certa, entra.
2. Duas janelas com o mesmo nome entram sem se derrubar.
3. Entrar com a câmera desligada; ligar depois; trocar de microfone e de câmera durante a chamada.
4. Mutar e desmutar; o outro lado vê o indicador.
5. Compartilhar uma janela de jogo; a outra janela vê a tela em destaque; parar o compartilhamento.
6. Negar a permissão de câmera no navegador: ainda entra na sala.
7. Parar o backend com a sala aberta: quem já está na chamada continua conectado (o token já foi emitido).
