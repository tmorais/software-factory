# Factory Console (ADR-0023): TypeScript compiled by tsc in a Node build stage, served by Caddy.
# Build context: repo root (see .dockerignore). The runtime image holds no Node and no npm packages.
FROM node:24.24.0-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS build
WORKDIR /src/console
COPY console/package.json console/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts --no-audit --no-fund
COPY console/tsconfig.json ./
COPY console/src ./src
COPY console/public ./public
RUN npx tsc -p tsconfig.json \
 && mkdir -p /out && cp -r public/. /out/ && cp -r dist/js /out/js

FROM caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d AS caddy
# The stock binary carries the file capability cap_net_bind_service, and the kernel refuses to exec such a binary under
# `cap_drop: ALL`. A plain cp drops the xattr; we listen on 8080 anyway.
RUN cp /usr/bin/caddy /caddy && ! getcap /caddy | grep -q .

# Runtime: alpine plus the capability-free binary (a `setcap -r` in the Caddy image would add a second 40 MB layer).
FROM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
RUN addgroup -g 10001 console && adduser -D -u 10001 -G console console
COPY --from=caddy /caddy /usr/bin/caddy
COPY deploy/docker/console/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /out /srv
ENV XDG_CONFIG_HOME=/tmp/caddy-config XDG_DATA_HOME=/tmp/caddy-data
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --retries=20 CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
