---
name: spoolctl
description: Add 3D printer filament purchases to Spoolman with the spoolctl CLI. Use when the user pastes or forwards a filament order (Amazon order page, order email, Bambu Lab store page, product titles) and wants the spools added to Spoolman, or asks whether an order was already added.
---

# Adding filament orders to Spoolman with spoolctl

`spoolctl` creates one Spoolman spool per physical spool. It expands packs,
splits the price per spool, matches existing filaments or Spoolman's catalogue,
and skips orders that were already imported. Let it do those steps; don't
re-implement them with Spoolman API calls.

Requirements: `spoolctl` on PATH (`brew install rgstephens/tap/spoolctl`),
`SPOOLMAN_URL` set, and `spoolctl init` run once on that Spoolman.

## Recommended flow: you read the order, spoolctl applies it

1. Run `spoolctl schema` once to see the plan format.
2. Write a plan from the user's text. Copy facts; never guess:
   - One order per order number. If the text has no order number, ask the user
     for one, or use `--no-order` if they don't have it.
   - Only filament they bought. Leave out recommendations and "items from your
     list". List other purchased items in `ignored_items`.
   - `material` is the base material (PLA, PLA+, PETG…). Finish and line words
     (Basic, Silk, Matte, 2.0, High Speed) go in `product_line`.
   - `spools_per_pack` = spools in one pack, `quantity` = packs bought,
     `net_weight_g` = net weight of one spool, `line_total` = price paid for the line.
   - `colors`: one entry if every spool is the same colour, otherwise one per
     spool in the pack. Only give `hex` if the text states it.
3. Preview it: `spoolctl import --plan plan.json --dry-run`
4. Show the user the table and the summary line. Ask before creating.
5. Create it: `spoolctl import --plan plan.json --yes --json`

Plans can also come from stdin: `spoolctl import --plan - --dry-run < plan.json`.

## Alternative: spoolctl reads the order itself

If `ANTHROPIC_API_KEY` is set, `spoolctl import order.txt --dry-run` reads the
text with Claude Haiku. Add `--save-plan plan.json` to keep the plan for edits.

## Exit codes

| Code | Meaning | What to do |
|---|---|---|
| 0 | Done, dry run finished, or nothing to do (already imported) | Report the result |
| 1 | Error (Spoolman unreachable, API error, extra fields missing) | Show the error. If it says to run `spoolctl init`, ask the user first |
| 2 | Bad usage or invalid plan | Fix the plan; the message gives the JSON path |
| 3 | Needs review | See below |
| 4 | Not confirmed | Re-run with `--yes` once the user agrees |

## Exit 3: needs review

The output lists each problem row and the close filaments. Two cases:
- **Several fit:** ask the user which one, then set `filament_id` (an existing
  Spoolman filament) or `external_id` (a catalogue entry) on that item in the plan.
- **No match:** for example, SUNLU "Silk PLA+ Gold" isn't in the catalogue, but
  "Silk 2.0 Gold" is. Show the close entries and ask. Pin the one they choose
  with `external_id`, or, if none is right, re-run with `--allow-new` to create
  a filament from the plan.

Never choose a candidate for the user without asking.

## Notes

- Re-running an import is safe: spools already created for the same order
  number and order line are counted and skipped. That also finishes an import
  that failed partway.
- `--location "Shelf A"` sets the location on new spools.
- `--json` output has `status` (`created`, `dry_run`, `nothing_to_do`,
  `needs_review`, `not_confirmed`, `error`), `summary`, `resolved` and `created`.
