#!/usr/bin/env bash
# `make test-intake` (spec 278): the store contract and the restart test against a real intake database.
# Without FACTORY_TEST_INTAKE_DB_URL it starts a throwaway one, with a key generated for this run, on a free
# loopback port, and removes it afterwards. A missing database fails; nothing is skipped.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -z "${FACTORY_TEST_INTAKE_DB_URL:-}" ]; then
  image=$(sed -n 's/^ *image: *\(extenddb\/[^ ]*\)$/\1/p' deploy/local/docker-compose.yml)
  [ -n "$image" ] || { echo "no intake database image in deploy/local/docker-compose.yml" >&2; exit 1; }
  name="intake-test-$$-$RANDOM"
  # Passed by name, so the values never appear in a process list.
  export EXTENDDB_DEV_ACCESS_KEY_ID="AKIA$(openssl rand -hex 8 | tr a-f A-F)"
  export EXTENDDB_DEV_SECRET_ACCESS_KEY="$(openssl rand -hex 32)"
  trap 'docker rm -f "$name" >/dev/null 2>&1 || true; docker volume rm "$name" >/dev/null 2>&1 || true' EXIT
  docker run -d --name "$name" --read-only --cap-drop ALL --security-opt no-new-privileges:true \
    -v "$name:/var/lib/extenddb" -p 127.0.0.1::18080 -e EXTENDDB_DEV_DISABLE_EXAMPLE_CREDENTIAL=1 \
    -e EXTENDDB_DEV_ACCESS_KEY_ID -e EXTENDDB_DEV_SECRET_ACCESS_KEY "$image" >/dev/null
  for _ in $(seq 1 60); do docker exec "$name" extenddb healthcheck >/dev/null 2>&1 && break; sleep 1; done
  port=$(docker port "$name" 18080/tcp | head -1 | awk -F: '{print $NF}')
  export FACTORY_TEST_INTAKE_DB_URL="http://127.0.0.1:$port"
  export FACTORY_TEST_INTAKE_DB_KEY_ID="$EXTENDDB_DEV_ACCESS_KEY_ID" FACTORY_TEST_INTAKE_DB_SECRET="$EXTENDDB_DEV_SECRET_ACCESS_KEY"
fi

echo "test-intake: database at $FACTORY_TEST_INTAKE_DB_URL"
go test -tags intake -race -count=1 -v ./internal/intake/...
