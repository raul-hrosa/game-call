# Publicar na AWS (uma máquina, Docker Compose + Caddy)

Uma instância EC2 roda dois containers: o **Caddy** (HTTPS automático, serve o
frontend e repassa `/api` ao backend) e o **backend** (Go + SQLite). O vídeo e o
áudio passam pelo LiveKit Cloud, não pela AWS.

## 1. Criar a máquina (console EC2)

1. **Launch instance** → Ubuntu Server 24.04 LTS, tipo **t3.small** (2 GB). Se o
   console marcar só tipos menores como "Free plan eligible", use `t3.micro`/`t4g.micro` e
   faça o passo do swap abaixo.
2. Par de chaves novo (baixe o `.pem`) e disco de 20 GB gp3.
3. Security group com **22** (só o seu IP), **80** e **443** (qualquer origem).
4. **Elastic IPs** → Allocate → Associate com a instância. Sem isso o IP muda a
   cada parada. (Todo IPv4 público custa ~US$ 0,005/h; os créditos cobrem.)

## 2. Domínio grátis (DuckDNS)

Em duckdns.org crie um subdomínio (ex.: `minhasala`) apontando para o Elastic IP.
O endereço será `minhasala.duckdns.org`.

## 3. Preparar o servidor

```bash
ssh -i chave.pem ubuntu@minhasala.duckdns.org
curl -fsSL https://get.docker.com | sudo sh && sudo usermod -aG docker $USER
exit   # entre de novo para o grupo valer

# só se a máquina tiver 1 GB: swap para a compilação não faltar memória
sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
```

## 4. Subir o sistema

```bash
git clone <url-do-repositório> app && cd app
cp backend/.env.example backend/.env
nano backend/.env        # veja a lista abaixo
echo "DOMAIN=minhasala.duckdns.org" > .env
docker compose up -d --build
```

No `backend/.env` do servidor:

- `LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`: use chaves **novas** (crie
  outras no painel do LiveKit; as de desenvolvimento ficam só na sua máquina).
- `ADMIN_PASSWORD`: senha longa. `ADMIN_JWT_SECRET`: `openssl rand -hex 32`.
- `ROOM_NAME`/`ROOM_PASSWORD`: apague as duas linhas (ou troque a senha) para não
  nascer uma sala com a senha de exemplo. As salas se criam em `/admin`.
- `SENTRY_DSN`: o do backend (opcional). O do frontend vai em `VITE_SENTRY_DSN`
  no `.env` da raiz, antes do `--build`.
- Não mexa em `PORT`, `DB_PATH`, `ALLOWED_ORIGIN` nem `TRUST_PROXY`: o
  `docker-compose.yml` já define.

O primeiro acesso demora um pouco: o Caddy pede o certificado HTTPS. Abra
`https://minhasala.duckdns.org/admin`.

## 5. Webhook do LiveKit

No painel do LiveKit, em Settings → Webhooks, cadastre
`https://minhasala.duckdns.org/api/livekit/webhook` (só ele alimenta o histórico).

## Operação

```bash
docker compose logs -f backend         # logs
docker compose ps                      # estado
git pull && docker compose up -d --build   # atualizar
docker compose down                    # parar (o banco e os certificados ficam nos volumes)

# backup do banco (salas, histórico, chat): pare o backend um instante para o arquivo não mudar no meio
docker compose stop backend
docker run --rm -v app_appdata:/data -v "$PWD":/out busybox tar czf /out/backup-$(date +%F).tgz /data
docker compose start backend
```

O nome do volume é `<pasta>_appdata` (confira com `docker volume ls`; no exemplo a pasta é `app`).

## Custos: o que vigiar

- Mantenha a conta no plano gratuito e os alertas do AWS Budgets ligados.
- Não crie NAT Gateway, Load Balancer nem RDS.
- Ao desligar o projeto, apague a instância, o volume e libere o Elastic IP.
