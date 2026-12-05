# spoolctl — plan

Spec: [SPEC.md](../SPEC.md). Status (4 Dec 2026): built, tested live (extraction via the CLIProxyAPI proxy, one real import), released as v0.1.0 (brew install rgstephens/tap/spoolctl verified).

## Decisions (user, 4 Dec 2026)
- Binary is `spoolctl` (repo stays `spoolman-ctl`).
- Bambu Lab items are imported like any other brand. No special handling for Bambuddy duplicates.
- `spoolctl init` may create spool extra fields `order_number`, `order_line`, `source` on the live Spoolman.
- Test fixtures come from real Amazon orders the user pastes, redacted (order number, address, names) before commit.
- Samples showed product text without order numbers → added `--order`, `--date`, `--no-order` (synthetic id).
- Bambu store order is us + 18 digits; fixture uses a fake one.

## Tasks
- [x] Scaffold: go.mod, cobra root, version/build date, Makefile, .goreleaser.yml, release + CI workflows, LICENSE
- [x] `internal/plan`: types, JSON Schema, validation (+ tests)
- [x] `internal/resolve`: normalisation, expand, price split, matching, dedupe, apply (+ tests, fake Spoolman e2e)
- [x] `internal/spoolman`: client
- [x] Review table, confirmation via /dev/tty, `--json`, exit codes, auto-saved plan on review
- [x] `internal/extract`: Haiku 5.5 structured output call + live test (SPOOLCTL_LIVE=1)
- [x] `init`, `schema`, `extract`, `version` commands
- [x] README; the skill moved to rgstephens/spoolman-skill (v0.2.0)
- [x] `spoolctl init` on live Spoolman (fields created; second run idempotent)
- [x] Dry-runs of the 3 sample plans against live Spoolman
- [x] `goreleaser release --snapshot` builds all platforms + formula
- [x] `make test-live` through the user's CLIProxyAPI (ANTHROPIC_BASE_URL + ANTHROPIC_AUTH_TOKEN): 3/3 pass
- [x] Real import: Bambu PLA Basic 10-pack → spools #5–#14, 6 new filaments; re-run: nothing to do
- [x] Create public GitHub repo and push (CI green)
- [x] RELEASE_TOKEN secret (fine-grained PAT, Contents write on the tap only), tag v0.1.0
- [x] Tap README entry; `brew install rgstephens/tap/spoolctl` installs 0.1.0

## Review
- Matching on real catalogue data: Bambu PLA Basic 10-pack reuses the 4 Bambuddy
  "PLA Basic" filaments by hex (+ name-word rule), 6 from catalogue, $8.59 each.
- SUNLU "PLA+2.0 Black" → catalogue `2.0 Black`. SUNLU "Silk PLA+ Gold" and
  "PETG Olive Green" are not in SpoolmanDB under those names → exit 3 with
  candidates (Silk 2.0 Gold / 2.0 Olive Green). Intended: user picks.
- Live extraction: Haiku returned an empty plan for the Bambu product page in
  about 1 call in 20 (also at medium effort): it decided a product page is not a
  purchase. Fixed with a prompt rule plus up to 2 retries when a plan has no
  items, and `minItems: 1` on colours. Unit-tested against a fake API.
- `--save-plan` used to write the plan before `--order`/`--date`/defaults, so a
  re-run with `--plan` lost the order number (and a `--no-order` id would change
  with the date). Now the saved plan includes them.
- Follow-up idea: interactive candidate picker on a TTY instead of editing the plan.
