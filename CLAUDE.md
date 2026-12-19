# ames-unifi-mcp

Go-based MCP server for UniFi Network controller management, distributed via npm (`ames-unifi-mcp`) and installed via `npx`.

## Commands

| Task | Command |
|------|---------|
| Build | `make build` |
| Build all platforms | `make build-all` (darwin/linux x arm64/amd64 -> `dist/`) |
| MCPB bundle | `make mcpb` (runs `build-all`, then packs the bundle; used by `docs/RELEASING.md`) |
| Test | `make test` (`go test -race -cover ./...`) |
| Lint | `make lint` (`golangci-lint run ./...`) |
| Clean | `make clean` |
| Docker | `make docker` (multi-arch buildx) |
| Research | `make research` (print API research sources before adding tools) |
| Release | Push a `v<version>` tag (see `docs/RELEASING.md`) |

## Non-obvious contracts

- **Inactive startup when unconfigured**: If `UNIFI_HOST` or credentials are absent (or caller-supplied 1Password references return nothing), `config.Load()` sets `cfg.NeedsAuth = true` instead of failing at startup. The server registers tools and short-circuits dispatch with `cfg.AuthHint()` so the plugin stays installed cleanly instead of erroring on launch.
- **Confirm gate**: Every mutating tool requires `"confirm": true` in input; without it, return a dry-run preview.
- **MAC address format**: The controller expects lowercase MACs (`aa:bb:cc:dd:ee:ff`).
- **Adding tools**: Record endpoint findings in `docs/api-research.md` (sources: `developer.ui.com`, `ubntwiki.com/products/software/unifi-controller/api`, `beez.ly/unifi-apis/`). Mark undocumented endpoints (device locate, per-client DPI stats, PoE power cycling) in their tool descriptions because firmware behavior can change across versions.

## Gotchas

- **Missing tool**: Tools register only when the controller firmware supports them, so if a tool isn't in `tool_index`, the controller firmware may be too old.
- **Self-signed certs**: Most UniFi controllers use self-signed TLS; set `UNIFI_VERIFY_SSL=false` or requests fail silently.
- **Session re-login thundering herd**: The client uses single-flight re-login so parallel batch calls do not hit the login endpoint simultaneously.
- **API key vs session auth scope**: API key auth covers Legacy and Integration APIs, but some v2 endpoints require session cookies. If a v2 tool fails with an API key, verify with username/password auth.
- **`tool_batch` parallelism**: `tool_batch` runs tools concurrently, so dependent operations (e.g., create network then assign device) require separate calls.
