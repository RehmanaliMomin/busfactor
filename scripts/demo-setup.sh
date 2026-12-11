#!/usr/bin/env bash
# Builds busfactor and the fictional "acme-payments" demo repository in a
# temporary directory, then prints shell commands to use them:
#
#   eval "$(./scripts/demo-setup.sh)"
#
# Every person in the demo repository is made up.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d -t busfactor-demo)"
(cd "$root" && CGO_ENABLED=0 go build -o "$tmp/bin/busfactor" ./cmd/busfactor)
(cd "$root" && go run ./tools/mkdemo "$tmp/acme-payments" >/dev/null)
echo "export PATH=\"$tmp/bin:\$PATH\"; cd \"$tmp/acme-payments\""
