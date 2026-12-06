# freebie-radar-agent

Agent CLI (`fradar`) for a [freebie-radar](https://github.com/ZiChuanLan/freebie-radar) instance.

## Layout

- `cmd/fradar` entry point
- `internal/cli` commands, JSON output, exit codes; `apply.go` is the only batch write path
- `internal/radar` HTTP client for the radar API (endpoints mirror the radar's `src/server/routes.ts`)
- `internal/config` flags > env > config file
- `internal/guard` `fradar guard`, the PreToolUse hook that only lets plain fradar commands through; keep its deny tests growing
- `internal/guide` the review rules, embedded and printed by `fradar guide`
- `skills/freebie-radar/SKILL.md` skill for agent harnesses; it points at `fradar guide` instead of repeating it

## Rules

- No tokens, private hostnames, internal addresses or personal names in code, tests or docs. Use `example.com` / `127.0.0.1`.
- stdout carries JSON results only; diagnostics go to stderr. Exit codes: 0 ok, 1 error, 2 not found, 3 config or auth, 64 usage.
- Never prompt. Every input comes from a flag, an env var, the config file or stdin.
- Anything that returns third-party post text carries the `untrusted` notice, ahead of the items.
- `apply` must only mark an item processed after its own writes succeeded.
- Check API behaviour against the radar's source, not its docs.
- `gofmt -l .` is empty and `go vet ./...` and `go test ./...` pass before a commit.
