package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rgstephens/spoolman-ctl/internal/extract"
	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/resolve"
	"github.com/rgstephens/spoolman-ctl/internal/review"
)

type importOpts struct {
	planPath string
	dryRun   bool
	yes      bool
	jsonOut  bool
	location string
	savePlan string
	allowNew bool
	order    string
	date     string
	noOrder  bool
}

func newImport() *cobra.Command {
	var o importOpts
	c := &cobra.Command{
		Use:   "import [file|-]",
		Short: "Read an order, review it, and create the spools",
		Long: `Read order text (a file, or - for stdin) with Claude, or a plan with --plan,
then show what would be created and ask before creating it.

Exit codes: 0 done or nothing to do, 1 error, 2 bad usage or invalid plan,
3 needs review (ambiguous or missing match), 4 not confirmed.`,
		Example: `  pbpaste | spoolctl import -
  spoolctl import order.txt --dry-run
  spoolctl import product.txt --order us100000000000000001 --date 2026-11-20
  spoolctl import --plan plan.json --yes --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runImport(cmd.Context(), cmd.OutOrStdout(), o, args)
		},
	}
	f := c.Flags()
	f.StringVar(&o.planPath, "plan", "", "apply this plan (file or -) instead of reading order text")
	f.BoolVar(&o.dryRun, "dry-run", false, "show what would be created; write nothing")
	f.BoolVarP(&o.yes, "yes", "y", false, "create without asking (required when not on a terminal)")
	f.BoolVar(&o.jsonOut, "json", false, "print the resolved plan and results as JSON")
	f.StringVar(&o.location, "location", "", "Spoolman location for new spools")
	f.StringVar(&o.savePlan, "save-plan", "", "write the extracted plan here (edit it, then re-run with --plan)")
	f.BoolVar(&o.allowNew, "allow-new", false, "create filaments that match nothing in Spoolman or its catalogue")
	f.StringVar(&o.order, "order", "", "order number, when the text has none (overrides an extracted one)")
	f.StringVar(&o.date, "date", "", "order date YYYY-MM-DD, when the text has none")
	f.BoolVar(&o.noOrder, "no-order", false, "accept text with no order number (uses a synthetic id)")
	return c
}

func runImport(ctx context.Context, stdout io.Writer, o importOpts, args []string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	switch {
	case o.planPath != "" && len(args) > 0:
		return exitf(ExitUsage, "give order text or --plan, not both")
	case o.planPath == "" && len(args) == 0:
		return exitf(ExitUsage, "give an order file, - for stdin, or --plan <file>")
	}

	pl, err := loadPlan(ctx, o, args)
	if err != nil {
		return err
	}
	extracted := o.planPath == ""
	pl.ApplyDefaults(plan.Overrides{OrderNumber: o.order, OrderDate: o.date, NoOrder: o.noOrder, Today: time.Now()})
	// Save after defaults, so a re-run with --plan gets the same order number
	// and date (a --no-order id depends on the date) without repeating flags.
	if extracted && o.savePlan != "" {
		if err := writePlan(pl, o.savePlan); err != nil {
			return exitf(ExitError, "save plan: %v", err)
		}
		fmt.Fprintf(os.Stderr, "Plan saved to %s\n", o.savePlan)
	}
	if err := pl.Validate(); err != nil {
		return exitf(ExitUsage, "invalid plan:\n%v", err)
	}

	sc, err := client()
	if err != nil {
		return err
	}
	env, missing, err := loadEnv(ctx, sc)
	if err != nil {
		return err
	}
	if len(missing) > 0 && !o.dryRun {
		return exitf(ExitError, "Spoolman has no spool extra field(s) %s; run `spoolctl init` once", strings.Join(missing, ", "))
	}

	res, err := resolve.Resolve(pl, env, resolve.Options{AllowNew: o.allowNew})
	if err != nil {
		return exitf(ExitUsage, "%v", err)
	}
	sum := review.Summarize(res, env)
	out := jsonResult{Result: res, Summary: sum, DryRun: o.dryRun}

	if !o.jsonOut {
		review.Print(stdout, res, warnColor())
		fmt.Fprintln(stdout)
		if len(missing) > 0 {
			fmt.Fprintf(stdout, "Note: run `spoolctl init` before importing (missing extra fields: %s).\n", strings.Join(missing, ", "))
		}
	}

	switch {
	case res.NeedsReview():
		out.Status = "needs_review"
		if extracted {
			out.PlanPath = keepPlan(pl, o.savePlan)
		}
		emitJSON(stdout, o.jsonOut, out)
		return exitf(ExitNeedsReview, "needs review: see the rows marked ⚠")
	case sum.Spools == 0:
		out.Status = "nothing_to_do"
		emitJSON(stdout, o.jsonOut, out)
		if !o.jsonOut {
			fmt.Fprintln(stdout, "Nothing to do: every spool on this order is already imported.")
		}
		return nil
	case o.dryRun:
		out.Status = "dry_run"
		emitJSON(stdout, o.jsonOut, out)
		if !o.jsonOut {
			fmt.Fprintf(stdout, "Dry run: would create %s.\n", describe(sum))
		}
		return nil
	}

	if !o.yes {
		ok, err := confirm(fmt.Sprintf("Create %s? [y/N] ", describe(sum)))
		if err != nil {
			out.Status = "not_confirmed"
			emitJSON(stdout, o.jsonOut, out)
			return exitf(ExitNotConfirmed, "%v; pass --yes to create without asking", err)
		}
		if !ok {
			out.Status = "not_confirmed"
			emitJSON(stdout, o.jsonOut, out)
			return exitf(ExitNotConfirmed, "not confirmed; nothing created")
		}
	}

	created, err := resolve.Apply(ctx, sc, env, res, resolve.ApplyOptions{
		Location: o.location,
		Progress: func(s resolve.CreatedSpool) {
			if !o.jsonOut {
				fmt.Fprintf(stdout, "  created spool #%d (filament #%d)\n", s.ID, s.FilamentID)
			}
		},
	})
	out.Created = created
	if err != nil {
		out.Status = "error"
		out.Error = err.Error()
		emitJSON(stdout, o.jsonOut, out)
		n := 0
		if created != nil {
			n = len(created.Spools)
		}
		return exitf(ExitError, "%v\n%d spool(s) were created before the error; re-running the same import creates only the rest", err, n)
	}
	out.Status = "created"
	emitJSON(stdout, o.jsonOut, out)
	if !o.jsonOut {
		fmt.Fprintf(stdout, "Done: %d spool(s), %d new filament(s), %d new vendor(s).\n", len(created.Spools), len(created.Filaments), len(created.Vendors))
	}
	return nil
}

type jsonResult struct {
	Status  string           `json:"status"`
	DryRun  bool             `json:"dry_run"`
	Summary review.Summary   `json:"summary"`
	Result  *resolve.Result  `json:"resolved"`
	Created *resolve.Created `json:"created,omitempty"`
	Error   string           `json:"error,omitempty"`
	// PlanPath is where an extracted plan that needs review was saved.
	PlanPath string `json:"plan_path,omitempty"`
}

func emitJSON(w io.Writer, on bool, v any) {
	if !on {
		return
	}
	jsonEmitted = true
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func describe(s review.Summary) string {
	parts := []string{plural(s.Spools, "spool")}
	if s.Filaments > 0 {
		parts = append(parts, plural(s.Filaments, "new filament"))
	}
	if s.Vendors > 0 {
		parts = append(parts, plural(s.Vendors, "new vendor"))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, s string) string {
	if n == 1 {
		return "1 " + s
	}
	return fmt.Sprintf("%d %ss", n, s)
}

// loadPlan reads --plan, or extracts a plan from order text with Claude.
func loadPlan(ctx context.Context, o importOpts, args []string) (*plan.Plan, error) {
	if o.planPath != "" {
		b, err := readInput(o.planPath)
		if err != nil {
			return nil, exitf(ExitUsage, "%v", err)
		}
		pl, err := plan.Parse(b)
		if err != nil {
			return nil, exitf(ExitUsage, "%v", err)
		}
		return pl, nil
	}
	pl, err := extractFrom(ctx, args[0])
	if err != nil {
		return nil, err
	}
	return pl, nil
}

func extractFrom(ctx context.Context, name string) (*plan.Plan, error) {
	b, err := readInput(name)
	if err != nil {
		return nil, exitf(ExitUsage, "%v", err)
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil, exitf(ExitUsage, "no order text in %s", name)
	}
	fmt.Fprintf(os.Stderr, "Reading the order with %s…\n", g.model)
	pl, u, err := extract.Extract(ctx, string(b), g.model, g.timeout)
	if err != nil {
		return nil, err
	}
	items := 0
	for _, o := range pl.Orders {
		items += len(o.Items)
	}
	fmt.Fprintf(os.Stderr, "Found %s (%d input, %d output tokens).\n", plural(items, "filament item"), u.InputTokens, u.OutputTokens)
	return pl, nil
}

func loadEnv(ctx context.Context, sc spoolmanReader) (*resolve.Env, []string, error) {
	env := &resolve.Env{}
	var err error
	if env.Vendors, err = sc.Vendors(ctx); err != nil {
		return nil, nil, err
	}
	if env.Filaments, err = sc.Filaments(ctx); err != nil {
		return nil, nil, err
	}
	if env.Spools, err = sc.Spools(ctx); err != nil {
		return nil, nil, err
	}
	if env.Catalog, err = sc.ExternalFilaments(ctx); err != nil {
		return nil, nil, err
	}
	missing, err := missingFields(ctx, sc)
	if err != nil {
		return nil, nil, err
	}
	return env, missing, nil
}

// confirm asks on the terminal. It reads /dev/tty so it works when the order
// text came in on stdin.
func confirm(prompt string) (bool, error) {
	tty, err := os.Open("/dev/tty")
	if err != nil || !isTTY(tty) {
		return false, errors.New("not on a terminal")
	}
	defer tty.Close()
	fmt.Fprint(os.Stderr, prompt)
	line, _ := bufio.NewReader(tty).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes", nil
}

func warnColor() func(string) string {
	if g.noColor || !isTTY(os.Stdout) {
		return nil
	}
	return func(s string) string { return "\x1b[33m" + s + "\x1b[0m" }
}

// keepPlan makes sure an extracted plan that needs review is on disk, so it
// can be fixed and re-applied without calling the model again.
func keepPlan(pl *plan.Plan, saved string) string {
	path := saved
	if path == "" {
		f, err := os.CreateTemp("", "spoolctl-plan-*.json")
		if err != nil {
			return ""
		}
		f.Close()
		path = f.Name()
		if writePlan(pl, path) != nil {
			return ""
		}
	}
	fmt.Fprintf(os.Stderr, "\nThe plan is saved at %s.\nSet filament_id or external_id on the item (or use --allow-new), then run:\n  spoolctl import --plan %s\n\n", path, path)
	return path
}

func writePlan(pl *plan.Plan, path string) error {
	b, err := json.MarshalIndent(pl, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
