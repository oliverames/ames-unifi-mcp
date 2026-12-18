# Review instructions

Failure in this repo means executing a mutating UniFi controller action without `"confirm": true` or outside the active permission profile (`read-only`/`standard`/`admin`), crashing at startup when credentials are absent instead of setting `cfg.NeedsAuth = true`, leaking controller secrets in errors/logs/Sentry reports, or breaking lazy/eager tool registration. Those are always Important.

- Every claim about behavior needs a file path and line number as evidence.
- If a bug is part of a pattern, name the pattern so every handler gets fixed.
- When adding or modifying tools, check confirm-gate dry-run behavior, lowercase MAC handling, permission-profile gating, and whether undocumented endpoints are marked in descriptions and `docs/api-research.md`.
- When touching HTTP client auth or `tool_batch`, check single-flight re-login safety and session-cookie vs API-key scope on v2 endpoints.
- Skip `dist/`, lockfiles, and anything `make test` (`go test -race -cover ./...`) or `make lint` already checks.
- Style and naming are a Nit. Report five of those at most.
