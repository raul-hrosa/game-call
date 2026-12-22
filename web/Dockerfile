# syntax=docker/dockerfile:1
# Compila o frontend e serve os arquivos estáticos com o Caddy, que também
# repassa /api ao backend (mesma origem: sem CORS no navegador).
FROM node:22-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
ARG VITE_SENTRY_DSN=""
ENV VITE_SENTRY_DSN=$VITE_SENTRY_DSN
RUN npm run build

FROM caddy:2-alpine
COPY --from=build /src/dist /srv
COPY Caddyfile /etc/caddy/Caddyfile
