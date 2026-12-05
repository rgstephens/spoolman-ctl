package extract

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/resolve"
)

// TestLiveExtraction sends each testdata order to the model and compares the
// fields matching depends on with the hand-written <name>.plan.json.
// It costs real money, so it runs only with SPOOLCTL_LIVE=1.
func TestLiveExtraction(t *testing.T) {
	if os.Getenv("SPOOLCTL_LIVE") != "1" {
		t.Skip("set SPOOLCTL_LIVE=1 (and ANTHROPIC_API_KEY) to call the Claude API")
	}
	model := os.Getenv("SPOOLCTL_MODEL")
	files, _ := filepath.Glob("../../testdata/orders/*.txt")
	if len(files) == 0 {
		t.Fatal("no testdata orders")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			text, _ := os.ReadFile(f)
			wantB, err := os.ReadFile(strings.TrimSuffix(f, ".txt") + ".plan.json")
			if err != nil {
				t.Fatal(err)
			}
			want, err := plan.Parse(wantB)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			got, u, err := Extract(ctx, string(text), model, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %d in / %d out tokens", u.Model, u.InputTokens, u.OutputTokens)
			compare(t, want, got)
		})
	}
}

func compare(t *testing.T, want, got *plan.Plan) {
	t.Helper()
	if len(got.Orders) != len(want.Orders) {
		t.Fatalf("orders: got %d, want %d", len(got.Orders), len(want.Orders))
	}
	for oi, wo := range want.Orders {
		gotO := got.Orders[oi]
		if gotO.Source != wo.Source {
			t.Errorf("source: got %q, want %q", gotO.Source, wo.Source)
		}
		if plan.Str(gotO.OrderNumber) != plan.Str(wo.OrderNumber) || plan.Str(gotO.OrderDate) != plan.Str(wo.OrderDate) {
			t.Errorf("order: got %q %q, want %q %q", plan.Str(gotO.OrderNumber), plan.Str(gotO.OrderDate), plan.Str(wo.OrderNumber), plan.Str(wo.OrderDate))
		}
		if len(gotO.IgnoredItems) != len(wo.IgnoredItems) {
			t.Errorf("ignored_items: got %q, want %d", gotO.IgnoredItems, len(wo.IgnoredItems))
		}
		if len(gotO.Items) != len(wo.Items) {
			t.Fatalf("items: got %d, want %d", len(gotO.Items), len(wo.Items))
		}
		for ii, w := range wo.Items {
			g := gotO.Items[ii]
			vk := resolve.VendorKey(plan.Str(w.Brand))
			check := func(field string, got, want any) {
				if got != want {
					t.Errorf("item %d %s: got %v, want %v", ii, field, got, want)
				}
			}
			check("brand", resolve.VendorKey(plan.Str(g.Brand)), vk)
			check("material", resolve.Material(plan.Str(g.Material)), resolve.Material(plan.Str(w.Material)))
			check("spools_per_pack", intOr(g.SpoolsPerPack, len(g.Colors)), intOr(w.SpoolsPerPack, len(w.Colors)))
			check("quantity", intOr(g.Quantity, 1), intOr(w.Quantity, 1))
			check("line_total", floatOr(g.LineTotal), floatOr(w.LineTotal))
			check("net_weight_g", floatOr(g.NetWeightG, 1000), floatOr(w.NetWeightG, 1000))
			if len(g.Colors) != len(w.Colors) {
				t.Errorf("item %d colours: got %d, want %d", ii, len(g.Colors), len(w.Colors))
				continue
			}
			for ci := range w.Colors {
				// The catalogue name is what matching uses, so compare that.
				check("name", resolve.ExpectedName(vk, plan.Str(g.ProductLine), g.Colors[ci].Name),
					resolve.ExpectedName(vk, plan.Str(w.ProductLine), w.Colors[ci].Name))
			}
		}
	}
}

func intOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

func floatOr(p *float64, def ...float64) float64 {
	if p == nil {
		if len(def) > 0 {
			return def[0]
		}
		return -1
	}
	return *p
}
