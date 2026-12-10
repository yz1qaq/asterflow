#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
mkdir -p .runtime
if [[ ! -f .runtime/classroom.env ]]; then
  temp=$(mktemp .runtime/env.XXXXXX)
  trap 'rm -f "$temp"' EXIT
  for key in PLATFORM_PASSWORD CROSSBORDER_PASSWORD INSURANCE_PASSWORD JWT_SECRET CREDENTIAL_KEY RUNNER_TOKEN OBJECT_PASSWORD; do
    printf '%s=%s\n' "$key" "$(openssl rand -hex 32)" >>"$temp"
  done
  # Atomic creation keeps concurrent first starts on the same credentials.
  ln "$temp" .runtime/classroom.env 2>/dev/null || test -f .runtime/classroom.env
fi
compose=(docker compose --env-file .runtime/classroom.env -f compose.yaml)
if [[ "${ASTERFLOW_TRACING:-0}" == 1 ]]; then compose+=(-f deploy/classroom-tracing.yaml); fi
case "${1:-up}" in
  up)
    "${compose[@]}" build app sandbox-runner
    "${compose[@]}" up -d --wait --wait-timeout 360
    printf '\n管理台 http://127.0.0.1:%s/\n课程 http://127.0.0.1:%s/learn/\n' "${ASTERFLOW_PORT:-18765}" "${ASTERFLOW_PORT:-18765}"
    ;;
  down) "${compose[@]}" down --remove-orphans ;;
  ps) "${compose[@]}" ps -a ;;
  logs) "${compose[@]}" logs --tail 100 -f ;;
  migrate) "${compose[@]}" run --rm migrate -up ;;
  config) "${compose[@]}" config --quiet ;;
  *) echo "usage: $0 {up|down|ps|logs|migrate|config}" >&2; exit 2 ;;
esac
