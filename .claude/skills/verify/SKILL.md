---
name: verify
description: Run targeted local verification for ames-unifi-mcp changes. Use before committing, when asked to verify or check a change, or before handoff in ames-unifi-mcp (Go MCP server for UniFi, confirm gates and permission profiles).
---

# Verify ames-unifi-mcp

Run the full local verification pass before committing or tagging a release.

`bash scripts/check.sh` is the pre-PR gate: it runs the CI checks that work offline, and the cloud Stop hook runs it too.

## Steps

1. Run race-checked unit tests, linter, and binary build:
   ```bash
   make test
   make lint
   make build
   ```
2. Smoke-test unconfigured startup to confirm the server does not crash when `UNIFI_HOST` and credentials are absent (`cfg.NeedsAuth = true` path):
   ```bash
   printf '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"verify","version":"0.1"}}}\n' \
     | env -u UNIFI_HOST -u UNIFI_API_KEY -u UNIFI_USERNAME -u UNIFI_PASSWORD ./ames-unifi-mcp
   ```
   Confirm a valid JSON-RPC `initialize` response is returned on stdout without exiting nonzero.
3. For mutating tools added or changed, confirm a call without `"confirm": true` returns a dry-run preview rather than mutating state.
4. Report exact commands run and observed results.
