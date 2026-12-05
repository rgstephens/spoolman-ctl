package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/resolve"
	"github.com/rgstephens/spoolman-ctl/internal/spoolman"
)

// spoolmanReader is what import and init read from Spoolman.
type spoolmanReader interface {
	Vendors(context.Context) ([]spoolman.Vendor, error)
	Filaments(context.Context) ([]spoolman.Filament, error)
	Spools(context.Context) ([]spoolman.Spool, error)
	ExternalFilaments(context.Context) ([]spoolman.ExternalFilament, error)
	SpoolFields(context.Context) ([]spoolman.Field, error)
}

// spoolFields are the extra fields spoolctl writes, with their display names.
var spoolFields = []struct{ key, name string }{
	{resolve.FieldOrderNumber, "Order number"},
	{resolve.FieldOrderLine, "Order line"},
	{resolve.FieldSource, "Source"},
}

func missingFields(ctx context.Context, sc spoolmanReader) ([]string, error) {
	fields, err := sc.SpoolFields(ctx)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, f := range fields {
		have[f.Key] = true
	}
	var missing []string
	for _, f := range spoolFields {
		if !have[f.key] {
			missing = append(missing, f.key)
		}
	}
	return missing, nil
}

func newInit() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Check Spoolman and add the spool extra fields spoolctl uses",
		Long: `Check that Spoolman is reachable and create the spool extra fields
order_number, order_line and source (text) if they are missing. spoolctl uses
them to skip orders that were already imported. Safe to run again.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			sc, err := client()
			if err != nil {
				return err
			}
			info, err := sc.Info(ctx)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Spoolman %s at %s\n", info.Version, g.spoolmanURL)
			missing, err := missingFields(ctx, sc)
			if err != nil {
				return err
			}
			for _, f := range spoolFields {
				state := "present"
				for _, m := range missing {
					if m == f.key {
						if err := sc.AddSpoolField(ctx, f.key, f.name); err != nil {
							return err
						}
						state = "created"
					}
				}
				fmt.Fprintf(out, "  spool field %-13s %s\n", f.key, state)
			}
			cat, err := sc.ExternalFilaments(ctx)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Catalogue (%s): %d filaments\n", info.ExternalDBName, len(cat))
			return nil
		},
	}
}

func newSchema() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the plan JSON Schema",
		Long: `Print the JSON Schema for plans read by "spoolctl import --plan".

Beyond the schema, a plan item may set filament_id (an existing Spoolman
filament) or external_id (a Spoolman catalogue id) to pin its match.
Missing fields default to: quantity 1, spools_per_pack = number of colours,
net_weight_g 1000, diameter_mm 1.75, order_date today.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := cmd.OutOrStdout().Write(plan.SchemaJSON)
			return err
		},
	}
}

func newExtract() *cobra.Command {
	var order, date string
	var noOrder bool
	c := &cobra.Command{
		Use:   "extract <file|->",
		Short: "Read order text with Claude and print the plan (no Spoolman calls)",
		Long: `Read order text with Claude and print the plan JSON on stdout. Edit it if
needed, then apply it with "spoolctl import --plan". Problems that would stop
an import are listed on stderr.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			pl, err := extractFrom(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if order != "" || date != "" || noOrder {
				pl.ApplyDefaults(plan.Overrides{OrderNumber: order, OrderDate: date, NoOrder: noOrder, Today: time.Now()})
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(pl); err != nil {
				return err
			}
			// Validate a copy with defaults filled, so the printed plan stays as extracted.
			b, _ := json.Marshal(pl)
			cp, _ := plan.Parse(b)
			cp.ApplyDefaults(plan.Overrides{OrderNumber: order, OrderDate: date, NoOrder: noOrder, Today: time.Now()})
			if err := cp.Validate(); err != nil {
				fmt.Fprintf(os.Stderr, "Before importing, fix:\n%v\n", err)
			}
			return nil
		},
	}
	c.Flags().StringVar(&order, "order", "", "order number to put in the plan")
	c.Flags().StringVar(&date, "date", "", "order date YYYY-MM-DD to put in the plan")
	c.Flags().BoolVar(&noOrder, "no-order", false, "use a synthetic order id when the text has none")
	return c
}
