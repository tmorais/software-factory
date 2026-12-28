# Model gateway (spec 298): Caddy, pinned to the console's digest. Build context: repo root.
FROM caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d AS caddy
# The stock binary carries cap_net_bind_service, which the kernel refuses to exec under `cap_drop: ALL`; cp drops it.
RUN cp /usr/bin/caddy /caddy && ! getcap /caddy | grep -q .

FROM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
RUN apk add --no-cache ca-certificates && addgroup -g 10003 gateway && adduser -D -u 10003 -G gateway gateway
COPY --from=caddy /caddy /usr/bin/caddy
COPY deploy/docker/model-gateway/Caddyfile /etc/caddy/Caddyfile
ENV XDG_CONFIG_HOME=/tmp/caddy-config XDG_DATA_HOME=/tmp/caddy-data
USER 10003:10003
EXPOSE 8088
HEALTHCHECK --interval=5s --timeout=3s --retries=20 CMD wget -q -O /dev/null http://127.0.0.1:8089/ || exit 1
ENTRYPOINT ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
