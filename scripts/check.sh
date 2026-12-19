#!/bin/bash
# Fast pre-PR checks, mirroring .github/workflows/ci.yml. Runs on macOS and Linux from a fresh clone.
# govulncheck and the cross-platform release build are left to CI because they need the network or take longer.
set -uo pipefail
cd "$(dirname "$0")/.."

FAILED=()
run() { local name="$1"; shift; echo "== $name"; "$@" || FAILED+=("$name"); }

BIN="$(mktemp -d)/ames-unifi-mcp"
trap 'rm -rf "$(dirname "$BIN")"' EXIT

run "go mod verify" go mod verify
run "gofmt" bash -c 'out="$(gofmt -l .)"; [ -z "$out" ] || { echo "$out"; exit 1; }'
run "go vet" go vet ./...
run "go test -race" go test -race ./...
# CI pins Go to go.mod; staticcheck cannot read export data from newer toolchains, so match it.
GOMOD_GO="$(awk '/^go /{print $2}' go.mod)"
run "staticcheck" env GOTOOLCHAIN="go$GOMOD_GO" go run honnef.co/go/tools/cmd/staticcheck@2026.1 ./...
run "node syntax" node --check bin/ames-unifi-mcp scripts/build-mcpb.mjs mcpb/server/launch.js
run "go build" go build -o "$BIN" ./cmd/ames-unifi-mcp/
smoke() {
  local out
  out="$(printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"check","version":"0.1"}}}' \
    | env -u UNIFI_HOST -u UNIFI_API_KEY -u UNIFI_USERNAME -u UNIFI_PASSWORD "$BIN" 2>/dev/null)"
  echo "$out" | grep -q '"result"' || { echo "no initialize result: $out"; return 1; }
}
[ -x "$BIN" ] && run "unconfigured startup smoke" smoke

if [ ${#FAILED[@]} -gt 0 ]; then
  printf 'Failed checks:\n'; printf '  - %s\n' "${FAILED[@]}"; exit 1
fi
echo "All checks passed"
