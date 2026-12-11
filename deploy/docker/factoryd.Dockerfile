# factoryd: Factory API + playbook worker (local profile, ADR-0014).
# Build context: repo root (see .dockerignore).
FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY contracts ./contracts
COPY policies ./policies
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/factoryd ./cmd/factoryd

# Alpine (not distroless) so step 3 can shell out to git for clone/push into the shared workspace.
FROM alpine:3.25
RUN apk add --no-cache ca-certificates git \
 && addgroup -g 10001 factory && adduser -D -u 10001 -G factory factory \
 && mkdir -p /workspace /ci /var/lib/factory/git && chown factory:factory /workspace /ci /var/lib/factory/git
COPY --from=build /out/factoryd /usr/local/bin/factoryd
# Same UID as the agent image so both can write the shared workspace volume.
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/factoryd"]
