#!/usr/bin/env bash
# Run rsg locally with rsg.dev.yaml (gitignored). Created from the example on
# first run, with a fresh secret key, the dev Postgres DSN, text logs and a
# loopback listen address. The binary is built to a fixed path and listens on
# 127.0.0.1 only, so the Windows firewall does not ask on every run. The UI is
# built first when web/dist has no build yet.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
. scripts/lib/env.sh

if [ ! -f rsg.dev.yaml ]; then
  key=$(head -c 32 /dev/urandom | base64)
  sed -e "s|^secret_key: \"\"|secret_key: \"$key\"|" \
      -e "s|^  dsn: .*|  dsn: \"$RSG_TEST_PG_DSN\"|" \
      -e "s|^  format: json .*|  format: text|" \
      -e "s|^listen: .*|listen: \"127.0.0.1:8080\"|" \
      rsg.example.yaml > rsg.dev.yaml
  echo "created rsg.dev.yaml"
fi

[ -f web/dist/index.html ] || bash scripts/build-ui.sh

bin=".cache/bin/rsg$(go env GOEXE)"
go build -o "$bin" ./cmd/rsg
exec "$bin" -config rsg.dev.yaml "$@"
