<img src="assets/icon.svg" width="64" height="64" alt="">

# spoolctl

Add filament orders to [Spoolman](https://github.com/Donkie/Spoolman) by pasting them.

```sh
pbpaste | spoolctl import -
```

```
Bambu Lab store us100000000000000001 · 2026-11-20
 #  Qty  Vendor     Material  Colour            Weight  Price  Filament
 1  1×   Bambu Lab  PLA       Jade White        1 kg    8.59   #3 PLA Basic
 2  1×   Bambu Lab  PLA       Sunflower Yellow  1 kg    8.59   new: Sunflower Yellow (catalogue)
 …
10  1×   Bambu Lab  PLA       Black             1 kg    8.59   #2 PLA Basic

Create 10 spools, 6 new filaments? [y/N]
```

Claude reads the order text once. Everything after that is ordinary code, so
the same input gives the same result every time:

- **One spool per physical spool:** a 4-pack becomes 4 spools, and a
  10-colour bundle becomes 10 spools of different colours.
- **Price per spool:** the line price is split to the cent, and any leftover
  cents go on the last spool.
- **Matching:** spoolctl uses your existing filaments first, then Spoolman's
  catalogue (SpoolmanDB). If nothing matches exactly, it stops and shows the
  closest entries instead of guessing.
- **No duplicates:** each spool records its order number and line, so
  re-running an order creates only the spools that are missing.

Works with Amazon order pages, order emails, Bambu Lab store pages and plain
product titles.

## Install

```sh
brew install rgstephens/tap/spoolctl
```

Or `go install github.com/rgstephens/spoolman-ctl@latest` (the binary is
named `spoolman-ctl` that way; rename it if you like).

## Setup

```sh
export SPOOLMAN_URL=http://spoolman.local:7912
export ANTHROPIC_API_KEY=sk-ant-...      # only needed to read order text
spoolctl init                            # once: adds 3 spool extra fields
```

To go through a proxy or gateway that speaks the Claude API, set
`ANTHROPIC_BASE_URL` and either `ANTHROPIC_API_KEY` or `ANTHROPIC_AUTH_TOKEN`
(sent as a bearer token).

`init` adds the text extra fields `order_number`, `order_line` and `source` to
spools. They appear in the Spoolman UI and don't change existing spools.

## Usage

```sh
spoolctl import order.txt                     # read, review, confirm, create
pbpaste | spoolctl import -                   # from the clipboard
spoolctl import order.txt --dry-run           # show only
spoolctl import product.txt --order 12345 --date 2026-11-20   # text without an order number
spoolctl import order.txt --save-plan p.json  # keep the plan to edit
spoolctl import --plan p.json                 # apply a plan; no model call
spoolctl extract order.txt > p.json           # plan only; no Spoolman calls
spoolctl schema                               # plan JSON Schema
```

| Flag | Meaning |
|---|---|
| `--dry-run` | Show what would be created; write nothing |
| `-y`, `--yes` | Don't ask. Required when not on a terminal |
| `--json` | Machine-readable result on stdout |
| `--location <s>` | Location for new spools |
| `--allow-new` | Create filaments that match nothing |
| `--order <id>`, `--date <YYYY-MM-DD>` | When the text has no order number or date |
| `--no-order` | Accept text without an order number (synthetic id) |
| `--save-plan <path>` | Write the extracted plan |
| `--spoolman-url`, `--model`, `--timeout`, `-v` | Global |

Exit codes: `0` done or nothing to do, `1` error, `2` bad usage or invalid plan,
`3` needs review, `4` not confirmed.

### When a row needs review

```
⚠ row 1: no catalogue entry or filament is named "Silk Gold".
  Close ones; pin one in the plan, or use --allow-new to create it:
    external_id sunlu_pla+_silk2.0gold_1000_175_p (Silk 2.0 Gold)
    external_id sunlu_pla+_silklightgold_1000_175_p (Silk Light Gold)

The plan is saved at /tmp/spoolctl-plan-123.json.
```

Add `"external_id": "sunlu_pla+_silk2.0gold_1000_175_p"` (or `"filament_id": 12`
for one of your filaments) to that item, then run `spoolctl import --plan <path>`.

## Use from AI agents

An agent can read the order itself and give spoolctl a plan, skipping the
Claude call:

```sh
spoolctl schema
spoolctl import --plan - --dry-run < plan.json
spoolctl import --plan - --yes --json < plan.json
```

The counting, matching and duplicate checks then stay in spoolctl instead of
in a prompt. [skills/spoolctl/SKILL.md](skills/spoolctl/SKILL.md) is a ready-made
skill for Claude Code and similar agents.

## Cost

One call to `claude-haiku-5-5` per paste, with low effort and structured
output. An order page is a few thousand tokens, which is well under a cent.
Change the model with `--model` or `SPOOLCTL_MODEL`.

## Development

```sh
make test        # unit tests, including a fake Spoolman end-to-end test
make test-live   # extraction against testdata/orders (needs ANTHROPIC_API_KEY)
make build       # bin/spoolctl
make release TAG=v0.1.0
```

See [SPEC.md](SPEC.md) for the matching rules and plan format.

## License

MIT
