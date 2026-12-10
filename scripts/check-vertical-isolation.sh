#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

for project in crossborder insurance; do
  other=crossborder
  if [[ "$project" == crossborder ]]; then other=insurance; fi
  deps=$(cd "projects/$project" && go list -deps ./...)
  if grep -E "^github[.]com/yz1qaq/asterflow/(internal|projects/$other)(/|$)" <<<"$deps"; then
    echo "$project imports a private implementation outside its own business boundary" >&2
    exit 1
  fi
done

echo "vertical project isolation check passed"
