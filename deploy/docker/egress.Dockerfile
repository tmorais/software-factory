# Egress proxy and port relay for the local profile (ADR-0020). One small image, two roles chosen by the first argument:
#   proxy  Squid forward proxy with a deny-by-default host:port allow-list built at start from the environment.
#   relay  socat TCP relays, so host ports can be published while the real services sit on `internal: true` networks.
# Neither role holds secrets. Both run non-root, read-only, with no capabilities.
FROM alpine:3.25
RUN apk add --no-cache squid socat \
 && addgroup -g 10002 egress && adduser -D -H -u 10002 -G egress egress
COPY deploy/docker/egress/entrypoint.sh /usr/local/bin/egress-entrypoint
USER 10002:10002
EXPOSE 3128
HEALTHCHECK --interval=5s --timeout=3s --retries=5 CMD nc -z 127.0.0.1 "${EGRESS_HEALTH_PORT:-3128}"
ENTRYPOINT ["/usr/local/bin/egress-entrypoint"]
CMD ["proxy"]
