<img src="assets/icon.svg" width="64" height="64" alt="">

# spoolctl

A command-line tool that adds filament orders to
[Spoolman](https://github.com/Donkie/Spoolman), built to be called by an AI
agent skill. The skill is
[rgstephens/spoolman-skill](https://github.com/rgstephens/spoolman-skill)
(a Claude Code plugin and a plain `SKILL.md`).

The agent does the part it is good at: reading an order page, email or product
title, and writing down what was bought as a small JSON plan. `spoolctl` does
the part that has to be exact every time:

- **One spool per physical spool:** a 4-pack becomes 4 spools, and a
  10-colour bundle becomes 10 spools of different colours.
- **Price per spool:** the line price is split to the cent, and any leftover
  cents go on the last spool.
- **Matching:** your existing filaments first, then Spoolman's catalogue
  (SpoolmanDB). If nothing matches exactly, it stops and lists the closest
  entries instead of guessing.
- **No duplicates:** each spool records its order number and line, so running
  an order again creates only the spools that are missing.
- **Review before writing:** a dry run shows a table to put in front of the
  user, and nothing is created without `--yes` or a confirmation.

## How a skill uses it

The [Spoolman skill](https://github.com/rgstephens/spoolman-skill) follows this
flow; any agent can do the same.


```
user pastes an order
        │
        ▼
agent writes plan.json            (spoolctl schema gives the format)
        │
        ▼
spoolctl import --plan plan.json --dry-run
        │   table + summary → agent shows the user, asks to confirm
        ▼
spoolctl import --plan plan.json --yes --json
```

For example, the user pastes an Amazon order with a SUNLU 4-pack and a
kitchen scale. The agent writes:

```json
{
  "version": 1,
  "orders": [
    {
      "source": "amazon",
      "order_number": "112-0000000-0000000",
      "order_date": "2026-11-11",
      "items": [
        {
          "title": "SUNLU PLA+ 2.0 Filament 1.75mm, 4-Pack 4kg, Black",
          "brand": "SUNLU",
          "material": "PLA+",
          "product_line": "2.0",
          "spools_per_pack": 4,
          "quantity": 1,
          "line_total": 59.99,
          "colors": [{ "name": "Black" }]
        }
      ],
      "ignored_items": ["Digital kitchen scale"]
    }
  ]
}
```

and runs a dry run:

```
$ spoolctl import --plan plan.json --dry-run
Amazon 112-0000000-0000000 · 2026-11-11
 #  Qty  Vendor  Material  Colour  Weight  Price          Filament
 1  4×   Sunlu   PLA+      Black   1 kg    14.99 (+0.03)  new: 2.0 Black (catalogue)
   not filament, skipped: Digital kitchen scale

Dry run: would create 4 spools, 1 new filament, 1 new vendor.
```

The plan only says what was bought. Splitting the pack, splitting the price,
finding "2.0 Black" in the catalogue and checking for an earlier import all
happen in `spoolctl`, so they don't depend on a prompt.

## Install

```sh
brew install rgstephens/tap/spoolctl
```

Or download a binary from
[Releases](https://github.com/rgstephens/spoolman-ctl/releases), or
`go install github.com/rgstephens/spoolman-ctl@latest` (that binary is named
`spoolman-ctl`).

## Setup

```sh
export SPOOLMAN_URL=http://spoolman.local:7912
spoolctl init        # once per Spoolman
```

`init` adds three text extra fields to spools: `order_number`, `order_line`
and `source`. Duplicate checks use them. They show in the Spoolman UI and don't
change existing spools.

## The plan

`spoolctl schema` prints the JSON Schema. The fields that matter most:

| Field | Meaning |
|---|---|
| `source` | `amazon`, `bambu` or `other` |
| `order_number`, `order_date` | Order id and `YYYY-MM-DD`. Without an order number, pass `--order` or `--no-order` |
| `brand` | Filament brand as written; `Bambu`, `Bambu Lab` and `BambuLab` all match |
| `material` | Base material only: `PLA`, `PLA+`, `PETG`, `ABS`… |
| `product_line` | Line or finish words before the colour: `Basic`, `Matte`, `Silk`, `2.0` |
| `spools_per_pack`, `quantity` | Spools in one pack; packs bought |
| `net_weight_g` | Net weight of one spool (default 1000) |
| `line_total` | Price paid for the whole line |
| `colors` | One entry if all spools are the same colour, else one per spool in the pack. `name`, plus `hex` and `code` if the text gives them |
| `filament_id`, `external_id` | Pin an item to one of your filaments or a catalogue entry, after a review |
| `ignored_items` | Other things on the order, shown as skipped |

Missing optional fields get defaults: 1.75 mm, 1000 g, quantity 1, today's date.

## Commands

```sh
spoolctl schema                                   # plan JSON Schema
spoolctl import --plan plan.json --dry-run        # show what would be created
spoolctl import --plan plan.json --yes --json     # create; JSON result
spoolctl import --plan - --dry-run < plan.json    # plan on stdin
spoolctl init                                     # add the extra fields
spoolctl version
```

| Flag | Meaning |
|---|---|
| `--dry-run` | Show what would be created; write nothing |
| `-y`, `--yes` | Don't ask. Required when not on a terminal |
| `--json` | Machine-readable result on stdout |
| `--location <s>` | Location for new spools |
| `--allow-new` | Create filaments that match nothing |
| `--order <id>`, `--date <YYYY-MM-DD>` | Set the order number or date |
| `--no-order` | No order number: use one derived from the date and items |
| `--spoolman-url`, `--timeout`, `-v` | Global |

## For agents: results and exit codes

| Exit | `status` in `--json` | Meaning | What the agent does |
|---|---|---|---|
| 0 | `dry_run` | Dry run finished | Show the table, ask the user |
| 0 | `created` | Spools created | Report what was created |
| 0 | `nothing_to_do` | Every spool is already imported | Tell the user |
| 1 | `error` | Spoolman unreachable, API error, extra fields missing, or creating failed partway | Show `error`. After a partial failure, re-running is safe |
| 2 | `usage_error` | Bad flag or invalid plan; `error` gives the JSON path | Fix the plan or the command |
| 3 | `needs_review` | A row matched nothing, or several filaments | Ask the user, then pin it |
| 4 | `not_confirmed` | No terminal to confirm on and no `--yes` | Ask the user, re-run with `--yes` |

`--json` output has `status`, `summary` (`spools`, `filaments`, `vendors`,
`already_imported`), `resolved` (every row and its match) and, after creating,
`created`. Failures that happen before there is a result (exit 1 or 2) give
only `status` and `error`. With `--json`, stdout always holds exactly one JSON
object; the message is also printed on stderr.

### When a row needs review

```
⚠ row 1: no catalogue entry or filament is named "Silk Gold".
  Close ones; pin one in the plan, or use --allow-new to create it:
    external_id sunlu_pla+_silk2.0gold_1000_175_p (Silk 2.0 Gold)
    external_id sunlu_pla+_silklightgold_1000_175_p (Silk Light Gold)
```

The agent shows the user these options. It then sets
`"external_id": "sunlu_pla+_silk2.0gold_1000_175_p"` (or `"filament_id": 12`
for one of the user's filaments) on that item and runs the import again. If
none fits, `--allow-new` creates a filament from the plan.

## Optional: let spoolctl read the order text

Without an agent, `spoolctl` can write the plan itself by sending the text to
Claude Haiku once (well under a cent per order):

```sh
export ANTHROPIC_API_KEY=sk-ant-...
pbpaste | spoolctl import -                   # read, review, confirm, create
spoolctl import order.txt --save-plan p.json  # keep the plan to edit
spoolctl extract order.txt > p.json           # plan only; no Spoolman calls
```

Everything after the plan is the same code path as `--plan`. For a proxy or
gateway that speaks the Claude API, set `ANTHROPIC_BASE_URL` and either
`ANTHROPIC_API_KEY` or `ANTHROPIC_AUTH_TOKEN`. `--model` or `SPOOLCTL_MODEL`
changes the model.

## Development

```sh
make test        # unit tests, including a fake Spoolman end-to-end test
make test-live   # extraction against testdata/orders (calls the Claude API)
make build       # bin/spoolctl
```

Releases: push a `v*` tag. GoReleaser builds the binaries and updates the
formula in `rgstephens/homebrew-tap`. See [SPEC.md](SPEC.md) for the matching
rules and plan format.

## License

MIT
