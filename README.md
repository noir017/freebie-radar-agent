# freebie-radar-agent

[中文说明](README.zh-CN.md)

Let an AI agent review a self-hosted [freebie-radar](https://github.com/ZiChuanLan/freebie-radar) (资源雷达):
re-classify what the rules got wrong, star the items worth telling someone about, drop the noise,
and add block rules for recurring spam.

It ships as `fradar`, a single static binary built for agents and scripts:

- every command prints JSON on stdout, diagnostics on stderr, and stable exit codes;
- the review rules are built in (`fradar guide`), so an agent that is only allowed to run `fradar`
  still knows what to do;
- third-party post text is labelled as untrusted in every response;
- one write path, `fradar apply`, takes a whole batch of decisions, diffs them against the item,
  and only then marks the batch as processed.

An MCP server (`fradar mcp`) is planned on top of the same client.

## Install

Download an archive from [Releases](https://github.com/noir017/freebie-radar-agent/releases), or:

```sh
go install github.com/noir017/freebie-radar-agent/cmd/fradar@latest
```

## Configure

Settings come from flags, then the environment, then `~/.config/fradar/config.env`
(`KEY=VALUE` lines; the file must be mode `0600` if it holds a token):

| Variable | Meaning |
|---|---|
| `FRADAR_URL` | Radar base URL, e.g. `http://127.0.0.1:8788` |
| `FRADAR_TOKEN` | The instance's `ADMIN_TOKEN` (needed for every write) |
| `FRADAR_TOKEN_CMD` | Alternative: a shell command that prints the token, e.g. from a password manager |
| `FRADAR_CONFIG` | Another config file |

`fradar health` must report `"admin": true`.

## Review loop

```sh
fradar pending --limit 50          # unprocessed items, oldest first
fradar show 123                    # full text of one item
fradar apply --json '[            # write back and mark the batch processed (or JSON on stdin)
  {"id": 123, "kind": "freebie", "category": "ai", "action": "star", "note": "free API credit on sign-up"},
  {"id": 124, "kind": "noise", "action": "ignore"},
  {"id": 125}]'
```

"Processed" is the radar's own read flag: `pending` returns unread items and `apply` marks every
decision it applied as read. Items an agent did not decide on stay pending for the next run.
For a backlog, `fradar unread-ids` lists every pending id so several agents can each take a slice
with `fradar pending --ids ...`.

Other commands: `classify`, `mark`, `block list|add`, `sources [--failing]`, `taxonomy`, `guide`, `guard`.
Run `fradar help` for the full list.

## Running it unattended

Run any headless coding agent on a schedule, allow it to execute `fradar` and nothing else,
and give it a short prompt such as: *"Run `fradar guide` and follow it for one batch of `fradar pending --limit 80`."*
Restricting the agent's tools matters: it reads text written by strangers.

A prefix allow-list like `Bash(fradar:*)` is **not enough**. In testing, a harness that correctly
refused `fradar x; cmd`, `&&`, pipes and redirects still ran `fradar $(cmd)`, executing `cmd`.
Add `fradar guard` as a `PreToolUse` hook: it only lets through a single plain `fradar <command> …`
(review commands only, no global flags except `--pretty`, no expansion, substitution, redirection or
lists outside single quotes) or `fradar apply <<'EOF' … EOF` with a quoted delimiter, and exits `2`
with the reason otherwise.

```json
{"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "fradar guard"}]}]}}
```

For example, with an agent CLI that supports tool allow-lists and a settings file:

```sh
agent -p --tools "Bash,WebFetch" --allowedTools "Bash(fradar:*) WebFetch" --permission-mode dontAsk \
  --settings guard-hook.json \
  "Run fradar guide and follow it for one batch of fradar pending --limit 80."
```

A skill for agent harnesses that load `SKILL.md` files is in [skills/freebie-radar](skills/freebie-radar/SKILL.md).

## Exit codes

`0` ok · `1` error (including a partially failed `apply`) · `2` not found · `3` config or auth · `64` usage

## License

MIT
