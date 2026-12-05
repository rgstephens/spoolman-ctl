// Package review prints a resolved plan as a table for the user to check.
package review

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/resolve"
)

// Summary counts what an import would create.
type Summary struct {
	Spools    int `json:"spools"`    // to create
	Filaments int `json:"filaments"` // new filaments
	Vendors   int `json:"vendors"`   // new vendors
	Imported  int `json:"already_imported"`
}

// Summarize counts spools, new filaments and new vendors.
func Summarize(res *resolve.Result, env *resolve.Env) Summary {
	var s Summary
	fil := map[*resolve.Match]bool{}
	ven := map[string]bool{}
	have := map[string]bool{}
	for _, v := range env.Vendors {
		have[resolve.VendorKey(v.Name)] = true
	}
	for _, o := range res.Orders {
		for _, r := range o.Rows {
			if r.Imported {
				s.Imported++
				continue
			}
			s.Spools++
			if r.Match.Kind == resolve.KindCatalog || r.Match.Kind == resolve.KindNew {
				fil[r.Match] = true
				if k := resolve.VendorKey(r.Match.VendorName); !have[k] {
					ven[k] = true
				}
			}
		}
	}
	// Matches are per line and colour; the same catalogue entry on two lines
	// is one filament.
	names := map[string]bool{}
	for m := range fil {
		names[m.VendorName+"|"+m.Name] = true
	}
	s.Filaments, s.Vendors = len(names), len(ven)
	return s
}

// Print writes the review table.
func Print(w io.Writer, res *resolve.Result, warn func(string) string) {
	if warn == nil {
		warn = func(s string) string { return s }
	}
	for oi, o := range res.Orders {
		if oi > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, header(o.Order))
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, " #\tQty\tVendor\tMaterial\tColour\tWeight\tPrice\tFilament")
		var notes []string
		n := 0
		for _, g := range group(o.Rows) {
			r := g.row
			n++
			price := "—"
			if r.Price != nil {
				price = fmt.Sprintf("%.2f", *r.Price)
				if g.priceNote != "" {
					price += g.priceNote
				}
			}
			fil := filamentText(r)
			if !r.Imported && r.Match.NeedsReview() {
				fil = warn(fil)
				notes = append(notes, noteFor(n, r))
			}
			fmt.Fprintf(tw, "%2d\t%d×\t%s\t%s\t%s\t%s\t%s\t%s\n", n, g.count, r.Vendor, r.Material, colour(r.Color), weight(r.WeightG), price, fil)
		}
		tw.Flush()
		for _, it := range o.Order.IgnoredItems {
			fmt.Fprintf(w, "   not filament, skipped: %s\n", truncate(it, 70))
		}
		for _, s := range notes {
			fmt.Fprint(w, s)
		}
	}
}

func header(o plan.Order) string {
	src := map[string]string{"amazon": "Amazon", "bambu": "Bambu Lab store"}[o.Source]
	if src == "" {
		src = "Order"
	}
	return fmt.Sprintf("%s %s · %s", src, plan.Str(o.OrderNumber), plan.Str(o.OrderDate))
}

type grouped struct {
	row       resolve.Row
	count     int
	priceNote string
}

// group folds consecutive spools of the same line, colour, match and
// import state into one row. A leftover cent on the last spool is shown
// as "+0.01".
func group(rows []resolve.Row) []grouped {
	var out []grouped
	for _, r := range rows {
		if k := len(out) - 1; k >= 0 {
			g := &out[k]
			p := g.row
			if p.Item == r.Item && p.Color.Name == r.Color.Name && p.Match == r.Match && p.Imported == r.Imported {
				if eqPrice(p.Price, r.Price) {
					g.count++
					continue
				}
				if p.Price != nil && r.Price != nil {
					g.count++
					g.priceNote = fmt.Sprintf(" (+%.2f)", *r.Price-*p.Price)
					continue
				}
			}
		}
		out = append(out, grouped{row: r, count: 1})
	}
	return out
}

func eqPrice(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func filamentText(r resolve.Row) string {
	if r.Imported {
		return "already imported"
	}
	m := r.Match
	switch m.Kind {
	case resolve.KindExisting, resolve.KindPinned:
		return fmt.Sprintf("#%d %s", m.Filament.ID, plan.Str(m.Filament.Name))
	case resolve.KindCatalog:
		return fmt.Sprintf("new: %s (catalogue)", m.External.Name)
	case resolve.KindNew:
		return fmt.Sprintf("new: %s (not in catalogue)", m.New.Name)
	case resolve.KindAmbiguous:
		return fmt.Sprintf("⚠ %d candidates", len(m.Candidates))
	default:
		return "⚠ no match"
	}
}

func noteFor(n int, r resolve.Row) string {
	var b strings.Builder
	m := r.Match
	if m.Kind == resolve.KindAmbiguous {
		fmt.Fprintf(&b, "\n⚠ row %d: several filaments fit %q. Pin one in the plan (filament_id or external_id):\n", n, m.Name)
	} else {
		fmt.Fprintf(&b, "\n⚠ row %d: no catalogue entry or filament is named %q.\n", n, m.Name)
		if len(m.Candidates) > 0 {
			b.WriteString("  Close ones; pin one in the plan, or use --allow-new to create it:\n")
		} else {
			b.WriteString("  Nothing close. Use --allow-new to create it, or pin a filament_id in the plan.\n")
		}
	}
	for i, c := range m.Candidates {
		if i == 12 {
			fmt.Fprintf(&b, "    … and %d more\n", len(m.Candidates)-i)
			break
		}
		fmt.Fprintf(&b, "    %s\n", c)
	}
	return b.String()
}

func colour(c plan.Color) string {
	if c.Name == "" {
		return "—"
	}
	return c.Name
}

func weight(g float64) string {
	if g >= 1000 && int(g)%1000 == 0 {
		return fmt.Sprintf("%d kg", int(g)/1000)
	}
	return fmt.Sprintf("%g g", g)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
