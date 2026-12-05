# spoolctl — spec (draft 1, 4 Dec 2026)

`spoolctl` turns a pasted filament order (Amazon, the Bambu Lab store, or any
shop page / product text) into Spoolman spools.
A model reads the free-form order text once; everything after that is plain,
tested Go code. Agents can skip the model and hand `spoolctl` a structured plan.

- Repo: `github.com/rgstephens/spoolman-ctl` (public, MIT)
- Binary: `spoolctl`; installed with `brew install rgstephens/tap/spoolctl`
- Targets Spoolman ≥ 0.27 (REST API `/api/v1`, no auth)

## 1. Goals and non-goals

Goals
- Paste an order, review a table, confirm, and get one spool per physical spool.
- Same result every run: expanding packs, splitting prices, matching, and
  skipping duplicates are deterministic code with unit tests.
- Safe for agents: `--plan` input, `--json` output, `--dry-run`, stable exit
  codes, no prompts unless stdin/stdout are a TTY.

Non-goals (v1)
- Scraping Amazon or reading email. Input is text the user pastes or saves.
- Editing or deleting existing spools, filaments or vendors.
- Stores other than Amazon. The plan format allows them; the prompt is tuned for Amazon.
- An MCP server or long-running service.

## 2. Commands

```
spoolctl import <file|->                 extract with the model → plan → review → confirm → create
spoolctl import --plan <plan.json|->     skip the model; apply a structured plan
spoolctl extract <file|->                extract only; print the plan JSON (no Spoolman calls)
spoolctl schema                          print the plan JSON Schema (for agents)
spoolctl init                            check Spoolman; create the spool extra fields spoolctl uses
spoolctl version | --version             "spoolctl 0.1.0 (4 Dec 2026)"
```

`import` flags

| Flag | Default | Meaning |
|---|---|---|
| `--plan <path\|->` | — | Use this plan instead of calling the model |
| `--dry-run` | false | Resolve and print everything; write nothing |
| `--yes`, `-y` | false | Skip confirmation. Required when not on a TTY, otherwise exit 4 |
| `--json` | false | Print the resolved plan and the results as JSON on stdout |
| `--location <s>` | — | Spoolman location for new spools |
| `--save-plan <path>` | — | Write the extracted plan, so it can be edited and re-run with `--plan` |
| `--allow-new` | false | Allow creating vendors and filaments that match nothing (otherwise exit 3) |
| `--order <id>` | — | Order number when the text has none (overrides an extracted one) |
| `--date <YYYY-MM-DD>` | today | Order date when the text has none |
| `--no-order` | false | Accept text with no order number; a synthetic id is used (§6) |

Global flags: `--spoolman-url` (`$SPOOLMAN_URL`), `--model` (`$SPOOLCTL_MODEL`,
default `claude-haiku-5-5`), `--timeout` (30s), `-v/--verbose` (HTTP to stderr),
`--no-color` (`$NO_COLOR`).

Credentials: the Anthropic Go SDK's normal lookup (`ANTHROPIC_API_KEY`, then an
`ant auth login` profile). Only `import <file>` and `extract` need it.

Exit codes: `0` done (including "nothing to do"), `1` error, `2` bad usage or
invalid plan, `3` needs review (an ambiguous match, or no match without
`--allow-new`), `4` not confirmed.

## 3. Pipeline

```
text ──extract (LLM)──► plan ──validate──► expand ──► match ──► dedupe ──► review ──► create
                         ▲
              --plan ────┘
```

1. **Extract.** One Messages API call to `claude-haiku-5-5` with structured
   output (`output_config.format` = the plan JSON Schema), low effort. A typical
   order is ~2–4K input tokens, so well under $0.01 at $0.10/$0.50 per MTok.
   The prompt says: copy, don't guess. Unknown fields stay `null`. Every item
   keeps its original `title`.
2. **Validate.** Schema check plus rules in §4. Errors give the JSON path.
3. **Expand.** Each line item becomes `quantity × spools_per_pack` spools.
4. **Match.** Each spool gets a filament (§5).
5. **Dedupe.** Drop spools already in Spoolman for this order and line (§6).
6. **Review.** Print the table (§7). Ask `Create 6 spools? [y/N]` on the
   terminal (`/dev/tty`, so it works when the order came in on stdin). If a row
   needs review and the plan came from the model, the plan is saved to a temp
   file (or `--save-plan`) so it can be fixed without another model call.
7. **Create.** Create any new vendors and filaments first, then the spools.
   Stop at the first error and report what was created. Re-running is safe
   because of §6.

## 4. Plan JSON (version 1)

```json
{
  "version": 1,
  "orders": [
    {
      "source": "amazon",
      "order_number": "112-1234567-1234567",
      "order_date": "2026-11-28",
      "currency": "USD",
      "items": [
        {
          "title": "SUNLU PLA Plus Filament 1.75mm, 2 Pack 1kg Spool, Black+White",
          "asin": "B0XXXXXXXX",
          "brand": "SUNLU",
          "material": "PLA+",
          "product_line": null,
          "diameter_mm": 1.75,
          "net_weight_g": 1000,
          "spools_per_pack": 2,
          "quantity": 1,
          "line_total": 37.98,
          "colors": [
            {"name": "Black", "hex": null},
            {"name": "White", "hex": null}
          ],
          "filament_id": null,
          "external_id": null
        }
      ]
    }
  ]
}
```

Rules
- `source` is `amazon`, `bambu`, or `other` (the model picks it from the text).
- `order_number` is required, from the text or `--order`. If both are missing,
  exit 2 unless `--no-order` is given (§6). `order_date` defaults to today.
- `product_line` is the line or finish words that the catalogue puts before the
  colour (`2.0`, `Silk`, `Matte`, `Silk 2.0`), never the brand or material.
- `quantity` defaults to 1 when the text doesn't say.
- `colors` has either 1 entry (every spool that colour) or exactly
  `spools_per_pack` entries (one per spool in each pack). Any other count is exit 2.
- `quantity` is the number of packs, `line_total` is the price paid for the line
  (after item discounts, before tax/shipping). Either can be `null`; a missing
  price leaves the spool price empty.
- `filament_id` or `external_id` lets an agent (or a hand-edited plan) pin the
  match and skip §5.
- `net_weight_g` defaults to 1000 when `null`; `diameter_mm` to 1.75.

## 5. Matching

Normalisation, used everywhere:
- Vendor: case-fold, strip punctuation and spaces, then an alias table
  (`bambulab`→`Bambu Lab`, `elegoo`, `sunlu`, `polymaker`, `esun`, `overture`, …).
  Unknown brands keep the extracted spelling.
- Material: `PLA+`, `PLA Plus`, `PLA Pro`, `PLA+2.0` → `PLA+`; `PETG`, `PET-G` → `PETG`.
  Finish words (`Silk`, `Matte`, …) are never part of the material; they belong
  in `product_line`. A table, not a model.
- Product line: per-vendor aliases, e.g. Bambu Lab `Basic` → no prefix, because
  SpoolmanDB names Bambu PLA Basic Black just `Black`.
- Expected name = `<product line> <colour>`, normalised (case, spaces, `+`, `-`).
  Names are compared for **equality**, never substring: `Black` must not hit
  `2.0 Black` or `Silk Black`.
- Colour hex: copied from the catalogue entry when there is one, else the plan's `hex`.

Order, first hit wins:
1. **Pinned:** `filament_id` or `external_id` in the plan.
2. **Catalogue lookup** (`/external/filament`, SpoolmanDB): same manufacturer,
   material, diameter, weight, and name equal to the expected name. This gives
   the `external_id`, hex, density and empty-spool weight used below.
3. **Existing filament:** same vendor, material, diameter and weight, and one of
   - `external_id` equals the catalogue id,
   - name equals the expected name,
   - `color_hex` equals the catalogue hex **and** the name contains the product
     line words (so Bambuddy's `PLA Basic` / `000000` is Bambu Black, but a
     Matte line never reuses it).
   One hit → use it. Several → ambiguous (exit 3, list them).
4. **Create from catalogue** when step 2 found an entry and step 3 didn't:
   filament with `external_id`, plus the vendor if missing.
5. **No catalogue entry:** exit 3 listing *near* catalogue entries (same vendor
   and material, name contains every colour word), e.g. SUNLU Silk PLA+ Gold →
   `Silk 2.0 Gold`, `Silk Light Gold`. Pin one, or pass `--allow-new` to create
   a filament named from the plan.

Never a fuzzy "closest" pick: an unclear match stops for review. The fix is to
pin `filament_id`/`external_id` in the plan and re-run with `--plan`.

## 6. Duplicates

On first use `spoolctl init` creates these spool extra fields (text):
`order_number`, `order_line` (`<asin or line index>`), `source`.
Each created spool sets them, plus a comment such as
`Amazon 112-1234567-1234567, 28 Nov 2026`.

With `--no-order`, the id is `manual-<date>-<8 hex of sha256(normalised items)>`,
so re-running the same paste on the same day is still caught.

Before creating, `spoolctl` counts the spools (archived too) that already have
the same `order_number` + `order_line` and creates only the missing ones. A fully
imported order prints "already imported" and exits 0. A half-imported one is
finished.

## 7. Review table

```
Order 112-1234567-1234567 · 28 Nov 2026 · Amazon
 #  Vendor  Material  Colour  Weight  Price   Filament
 1  SUNLU   PLA+      Black   1000 g  18.99   #12 existing
 2  SUNLU   PLA+      White   1000 g  18.99   catalogue sunlu_pla+_white_1000_175 (new filament)
 3  Elegoo  PETG      Grey    1000 g  14.33   ⚠ 2 candidates: #7, #9
 4  Elegoo  PETG      Grey    1000 g  14.33   ⚠ 2 candidates: #7, #9
 5  Elegoo  PETG      Grey    1000 g  14.34   ⚠ 2 candidates: #7, #9
 —  already imported: 2 spools (line B0YYYYYYYY)
```

Price per spool = `line_total / spools in the line`, rounded to cents. The
leftover cents go on the last spool, so the line adds up exactly.

## 8. Created records

- Spool: `filament_id`, `price`, `initial_weight` = net weight,
  `spool_weight` from the filament or vendor, `location`, `comment`, `extra`.
- Filament: name (catalogue name, or `<product line> <colour>`), vendor,
  material, diameter, weight, density (catalogue, or a material default table),
  `color_hex` (or `multi_color_hexes`), temperatures and `external_id` from the
  catalogue entry.
- Vendor: name and, from the catalogue, `empty_spool_weight`.

## 9. Agent use

- `spoolctl schema` prints the plan schema; `spoolctl import --plan - --json --yes`
  takes the plan on stdin.
- With `--json`, stdout is always exactly one JSON object, failures included:
  errors before a result exists (bad flags, invalid plan, Spoolman unreachable)
  give `{"status": "usage_error" | "error", "error": "…"}` with exit 2 or 1.
- An agent that reads the order itself writes the plan and lets `spoolctl` do
  the counting, matching and duplicate checks.
- The skill lives in [rgstephens/spoolman-skill](https://github.com/rgstephens/spoolman-skill)
  (a `SKILL.md` and a Claude Code plugin). It describes that flow, including
  what to do on exit 3 (show candidates to the user, pin one, re-run).

## 10. Build, release, tests

- Go, cobra, `anthropic-sdk-go/v2`. Layout like poeusage: `cmd/`,
  `internal/{plan,extract,spoolman,match,review}`.
- `-ldflags` set `Version` and `BuildDate`; `--version` prints both.
- GoReleaser v2 (darwin/linux amd64+arm64, windows amd64) and a `brews:` entry
  for `rgstephens/homebrew-tap`, released by tagging `v*`. The release uses the workflow `GITHUB_TOKEN`; the formula push uses secret `RELEASE_TOKEN` (a PAT with Contents write on the tap only).
  Add `spoolctl` to the tap README.
- Tests: table tests for normalising, expanding, price splits and matching;
  an `httptest` fake Spoolman for dedupe and creation; orders in `testdata/orders/`
  (real product text from the user, order numbers replaced) with expected plans; an extraction test against those orders
  that runs only when `SPOOLCTL_LIVE=1`.
