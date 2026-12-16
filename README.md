# cpin

**Pin, find and reopen your Claude Code sessions from the terminal.**

Claude Code keeps every conversation, but finding the one you want again means
scrolling `/resume` in the right folder. cpin keeps a short list of the sessions
(and agents) you come back to, opens each one in its own folder with one
keystroke, and lets you search every past session on the machine — titles or
full conversation text — to pin the one you lost.

```
📌 cpin 🔎 type to search…                                        3/3 · type: all · sort: recent
  NAME                   TYPE    DESCRIPTION                              TAGS             LAST     #
▸ billing-migration      session Move invoices from the old billing serv… billing,stripe   2h ago   4
  flaky-e2e              session Hunting the flaky checkout e2e test      tests,ci         1d ago   2
  reviewer               agent   PR reviewer with our style rules         review           3d ago   9
────────────────────────────────────────────────────────────────────────────────────────────────
command      cd "~/code/billing" && claude -r 4f6c…
added        2026-12-02 10:14 · last opened 2h ago · opened 4 times
transcript   last written 2h ago · 3.0 MB
first msg    We need to move all invoices to Stripe
↑↓ move · enter open · type search · tab filter type · ^s sort · ^e edit · ^d unpin · ^r history
```

```
🕘 history 🔎 stripe                                                 2 sessions mention “stripe”
    TITLE                                                                  LAST      SIZE    HITS
▸ ★ Stripe invoice migration plan                                          2h ago    3.0 MB  212
    Rate limiter for public API                                            9d ago    5.0 MB  4
────────────────────────────────────────────────────────────────────────────────────────────────
command      cd "~/code/billing" && claude -r 4f6c…
title        Stripe invoice migration plan  ★ pinned as billing-migration
first msg    We need to move all invoices to Stripe
last msg     ok, write the backfill script
↑↓ move · enter open · ^a pin · type filter titles · ^f search contents · ^r pins · ^y copy cmd
```

## Install

With Go 1.26 or newer:

```sh
go install github.com/eaydin/cpin@latest
cpin setup        # installs the /pin slash command into Claude Code
```

`go install` puts the binary in `$(go env GOPATH)/bin` (usually `~/go/bin`), so
that folder must be on your `PATH`. If `cpin version` shows an older version
after updating, another `cpin` earlier on your `PATH` is being run instead:
`which -a cpin` lists them all.

Or download a binary for macOS, Linux or Windows from
[Releases](https://github.com/eaydin/cpin/releases) and put it on your `PATH`.

## Use

**Pin a session from inside it.** Type `/pin` in any Claude Code session. Claude
picks a name, a one-line description and tags from the conversation and saves
the pin; the session ID and folder are detected for you.

**Open a pin.** Run `cpin`, type a few letters, press enter. cpin changes to the
session's folder and runs `claude -r <id>` (or `claude --agent <name>` for an
agent). `cpin <name>` with an exact name skips the list.

**Find an old session.** Press `^r` (or run `cpin history`). Every session on the
machine is listed, newest first. Typing filters titles, folders and first/last
messages; `^f` searches the full text of every conversation and ranks the
matches. Press `^a` to pin the one you found, or enter to just open it.

### Keys

| Pins | |
|---|---|
| type | fuzzy filter: name, description, tags, folder, and for sessions the conversation title, first and last message |
| ↑↓ · ^p/^n · ^k/^j · PgUp/PgDn | move |
| enter | open |
| tab | all → sessions → agents |
| ^s | sort: recent → most used → name |
| ^e | edit name, description, tags |
| ^d | unpin (the session itself is never deleted) |
| ^y | copy the launch command |
| ^r | history |
| esc | clear the filter, then quit |

| History | |
|---|---|
| type | fuzzy filter: titles, folders, first and last messages |
| ^f | search inside conversations for every word you typed |
| ^a | pin the selected session |
| enter | open it without pinning |
| ^y | copy the launch command |
| ^r / esc | back to pins (esc clears the search first) |

Typing searches fuzzily and puts the best match first:

- **typos are forgiven**: `migraton` finds "migration", `bcpe` finds "BPCE"
- **letters in order** match in names, titles and tags: `stmig` finds "stripe migration"
- **case and accents are ignored** in any language: `ubersicht` finds "Übersicht",
  `istanbul` finds "İstanbul"
- every word you type must match somewhere in the row

A pinned session is also found by its conversation: its titles and its first
and last message. `^f` in history is the exact search through whole
conversations.

### Command line

```
cpin                      interactive list
cpin <query>              start with a search; an exact name opens directly
cpin history [query]      browse every past session (alias: h)
cpin add session <name> [--desc ".."] [--tags ".."] [--id ID] [--cwd DIR]
cpin add agent <name> <agent-name> [--desc ".."] [--tags ".."] [--cwd DIR]
cpin ls                   print the pins
cpin rm <name>            unpin
cpin setup [--force]      install the /pin slash command
cpin setup --statusline   show the pin in the status line (optional)
cpin status [--format F]  "📌 <name>" if the session is pinned (for the status line)
cpin version
```

`cpin add session` with no `--id` pins the Claude Code session it runs in, which
is what `/pin` uses.

### Status line (optional)

`cpin status` prints `📌 <pin name>` when the current session is pinned, and
prints nothing otherwise. It reads the session ID from the JSON Claude Code
sends to status line commands. It only reads the pin database, never creates
it, and stays silent on errors, so a broken setup leaves your status line as
it was.

This is opt-in: nothing changes until you turn it on with

```sh
cpin setup --statusline
```

If you have no status line yet, this adds `cpin status` as your status line in
`~/.claude/settings.json`, and saves the old file next to it as
`settings.json.cpin-backup`. To turn it off, remove the `"statusLine"` entry.

If you already have a status line, cpin does not change it. It prints a
wrapper script that adds the pin to your current one instead:

```sh
#!/bin/sh
input=$(cat)
line=$(printf '%s' "$input" | your-current-statusline-command)
pin=$(printf '%s' "$input" | cpin status --format ' · 📌 %s')
printf '%s%s' "$line" "$pin"
```

`--format` sets the output, with `%s` replaced by the pin name. Use
`--session ID` to check a session outside the status line.

## Sessions and agents

A **session** is a conversation: reopening it continues where you left off.
An **agent** is a reusable role defined in `.claude/agents/<name>.md` — it has
instructions but no memory, so opening it starts a fresh conversation in that
role. Pin a session to get back to the work; pin an agent to get the same kind
of help again.

## Privacy

cpin never connects to the network. It reads Claude Code's transcripts
(`~/.claude/projects/*/*.jsonl`) and stores two things in
`~/.claude/pins/pins.db` (SQLite):

- your pins, and
- a cache for the history view: each session's title, folder, and the first
  400 characters of its first and last message. A transcript is re-read only
  when it changes.

Delete the file at any time; pins are lost, the cache is rebuilt.

## Compatibility

cpin reads Claude Code's local transcript files, which are not a documented
interface. It uses the session titles Claude Code writes there (`/rename`
names and automatic titles) and the `CLAUDE_CODE_SESSION_ID` variable for
`/pin`. A Claude Code update can change these; cpin then falls back to showing
each session's first message. Please open an issue if something breaks.

| | |
|---|---|
| macOS | tested daily |
| Linux | tests run in CI; `^y` needs `wl-copy`, `xclip` or `xsel` |
| Windows | tests run in CI; not used day to day |

Colors adapt to light and dark terminals. If detection guesses wrong, set
`CPIN_THEME=light` or `CPIN_THEME=dark`. `CLAUDE_CONFIG_DIR` is respected, and
`CPIN_DB` points cpin at another database.

## Develop

```sh
go test ./...
CPIN_REAL=1 CPIN_REAL_QUERY="some words" go test -run Real -v   # against your own sessions, read-only
```

---

cpin is an independent project. It is not made by, affiliated with, or
endorsed by Anthropic. Claude and Claude Code are trademarks of Anthropic.

MIT License.
