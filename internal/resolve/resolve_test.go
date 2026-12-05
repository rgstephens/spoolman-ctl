package resolve

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/spoolman"
)

func p[T any](v T) *T { return &v }

func catalog(t *testing.T) []spoolman.ExternalFilament {
	t.Helper()
	b, err := os.ReadFile("testdata/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var c []spoolman.ExternalFilament
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// bambuddyEnv mirrors the live server: four "PLA Basic" filaments that
// Bambuddy created, told apart only by colour code.
func bambuddyEnv(t *testing.T) *Env {
	bambu := &spoolman.Vendor{ID: 1, Name: "Bambu Lab"}
	fil := func(id int, hex string) spoolman.Filament {
		return spoolman.Filament{ID: id, Name: p("PLA Basic"), Vendor: bambu, Material: p("PLA"),
			Density: 1.24, Diameter: 1.75, Weight: p(1000.0), ColorHex: p(hex)}
	}
	return &Env{
		Vendors:   []spoolman.Vendor{*bambu},
		Filaments: []spoolman.Filament{fil(1, "00AE42"), fil(2, "000000"), fil(3, "FFFFFF"), fil(4, "8E9089")},
		Catalog:   catalog(t),
	}
}

func prep(t *testing.T, pl *plan.Plan) *plan.Plan {
	t.Helper()
	pl.ApplyDefaults(plan.Overrides{Today: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)})
	if err := pl.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	return pl
}

func order(items ...plan.Item) *plan.Plan {
	return &plan.Plan{Version: 1, Orders: []plan.Order{{Source: "other", OrderNumber: p("X1"), Items: items}}}
}

func colors(names ...string) []plan.Color {
	out := make([]plan.Color, len(names))
	for i, n := range names {
		out[i] = plan.Color{Name: n}
	}
	return out
}

func TestBambuTenPack(t *testing.T) {
	names := []string{"Jade White", "Sunflower Yellow", "Pumpkin Orange", "Bambu Green", "Hot Pink", "Red", "Indigo Purple", "Cyan", "Gray", "Black"}
	pl := prep(t, order(plan.Item{
		Title: "PLA Basic 10 Pack", Brand: p("Bambu Lab"), Material: p("PLA"), ProductLine: p("Basic"),
		SpoolsPerPack: p(10), Quantity: p(1), LineTotal: p(85.90), Colors: colors(names...),
	}))
	res, err := Resolve(pl, bambuddyEnv(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	rows := res.Orders[0].Rows
	if len(rows) != 10 {
		t.Fatalf("got %d rows, want 10", len(rows))
	}
	existing := map[string]int{"Jade White": 3, "Bambu Green": 1, "Gray": 4, "Black": 2}
	for _, r := range rows {
		if *r.Price != 8.59 {
			t.Errorf("%s price %v, want 8.59", r.Color.Name, *r.Price)
		}
		if id, ok := existing[r.Color.Name]; ok {
			if r.Match.Kind != KindExisting || r.Match.Filament.ID != id {
				t.Errorf("%s: got %s %+v, want existing #%d", r.Color.Name, r.Match.Kind, r.Match.Filament, id)
			}
			continue
		}
		if r.Match.Kind != KindCatalog {
			t.Errorf("%s: got %s %v, want catalog", r.Color.Name, r.Match.Kind, r.Match.Candidates)
			continue
		}
		if !strings.HasPrefix(r.Match.External.ID, "bambulab_pla_") {
			t.Errorf("%s: external %s", r.Color.Name, r.Match.External.ID)
		}
	}
	if res.NeedsReview() {
		t.Error("NeedsReview = true")
	}
}

func TestSunluPLAPlus20Black(t *testing.T) {
	for _, tc := range []struct{ material, line string }{
		{"PLA+", "2.0"},
		{"PLA+2.0", ""},
		{"PLA Plus", "2.0"},
	} {
		it := plan.Item{Title: "SUNLU PLA+2.0 Black 4-Pack", Brand: p("SUNLU"), Material: p(tc.material),
			SpoolsPerPack: p(4), Quantity: p(1), Colors: colors("Black")}
		if tc.line != "" {
			it.ProductLine = p(tc.line)
		}
		res, err := Resolve(prep(t, order(it)), &Env{Catalog: catalog(t)}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		rows := res.Orders[0].Rows
		if len(rows) != 4 {
			t.Fatalf("%v: %d rows", tc, len(rows))
		}
		m := rows[0].Match
		if m.Kind != KindCatalog || m.External.ID != "sunlu_pla+_2.0black_1000_175_p" {
			t.Errorf("%v: got %s %v %v", tc, m.Kind, m.External, m.Candidates)
		}
		if rows[0].Vendor != "Sunlu" || rows[0].Price != nil {
			t.Errorf("%v: vendor %q price %v", tc, rows[0].Vendor, rows[0].Price)
		}
		if rows[0].Match != rows[3].Match {
			t.Error("rows of one colour should share a match")
		}
	}
}

func TestNoCatalogEntryListsNearOnes(t *testing.T) {
	cases := []struct {
		material, line, color string
		want                  []string
	}{
		{"PLA+", "Silk", "Gold", []string{"sunlu_pla+_silk2.0gold_1000_175_p", "sunlu_pla+_silklightgold_1000_175_p"}},
		{"PETG", "", "Olive Green", []string{"sunlu_petg_2.0olivegreen_1000_175_p", "sunlu_petg_highspeedmatte-olivegreen_1000_175_p"}},
	}
	for _, tc := range cases {
		it := plan.Item{Title: tc.color, Brand: p("SUNLU"), Material: p(tc.material), Colors: colors(tc.color), LineTotal: p(19.99)}
		if tc.line != "" {
			it.ProductLine = p(tc.line)
		}
		res, err := Resolve(prep(t, order(it)), &Env{Catalog: catalog(t)}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		m := res.Orders[0].Rows[0].Match
		if m.Kind != KindNoMatch {
			t.Fatalf("%s: got %s", tc.color, m.Kind)
		}
		joined := strings.Join(m.Candidates, "\n")
		for _, w := range tc.want {
			if !strings.Contains(joined, w) {
				t.Errorf("%s: candidates missing %s:\n%s", tc.color, w, joined)
			}
		}
		if !res.NeedsReview() {
			t.Error("NeedsReview = false")
		}

		// --allow-new creates it from the plan instead.
		res, _ = Resolve(prep(t, order(it)), &Env{Catalog: catalog(t)}, Options{AllowNew: true})
		m = res.Orders[0].Rows[0].Match
		if m.Kind != KindNew || m.New.Material != Material(tc.material) || res.NeedsReview() {
			t.Errorf("%s allow-new: %s %+v", tc.color, m.Kind, m.New)
		}
	}
}

func TestPinned(t *testing.T) {
	it := plan.Item{Title: "x", Brand: p("SUNLU"), Material: p("PLA+"), ProductLine: p("Silk"), Colors: colors("Gold"),
		ExternalID: p("sunlu_pla+_silk2.0gold_1000_175_p")}
	res, _ := Resolve(prep(t, order(it)), &Env{Catalog: catalog(t)}, Options{})
	if m := res.Orders[0].Rows[0].Match; m.Kind != KindCatalog || m.External.Name != "Silk 2.0 Gold" {
		t.Errorf("external pin: %s %v", m.Kind, m.External)
	}
	it = plan.Item{Title: "x", FilamentID: p(2)}
	res, _ = Resolve(prep(t, order(it)), bambuddyEnv(t), Options{})
	if m := res.Orders[0].Rows[0].Match; m.Kind != KindPinned || m.Filament.ID != 2 {
		t.Errorf("filament pin: %s", m.Kind)
	}
}

// A plain colour must not reuse a filament from another product line just
// because the colour code is the same.
func TestHexMatchRespectsProductLine(t *testing.T) {
	sunlu := &spoolman.Vendor{ID: 9, Name: "Sunlu"}
	env := &Env{
		Vendors:   []spoolman.Vendor{*sunlu},
		Filaments: []spoolman.Filament{{ID: 7, Name: p("Silk Black"), Vendor: sunlu, Material: p("PLA+"), Diameter: 1.75, Weight: p(1000.0), ColorHex: p("000000")}},
		Catalog:   catalog(t),
	}
	it := plan.Item{Title: "x", Brand: p("SUNLU"), Material: p("PLA+"), Colors: colors("Black")}
	res, _ := Resolve(prep(t, order(it)), env, Options{})
	m := res.Orders[0].Rows[0].Match
	if m.Kind != KindCatalog || m.External.ID != "sunlu_pla+_black_1000_175_p" {
		t.Errorf("got %s %v", m.Kind, m.Filament)
	}
}

func TestMatteDoesNotReuseBasic(t *testing.T) {
	// Matte Charcoal is 000000 in the catalogue, like Bambuddy's PLA Basic black.
	it := plan.Item{Title: "x", Brand: p("Bambu Lab"), Material: p("PLA"), ProductLine: p("Matte"), Colors: colors("Charcoal")}
	res, _ := Resolve(prep(t, order(it)), bambuddyEnv(t), Options{})
	m := res.Orders[0].Rows[0].Match
	if m.Kind != KindCatalog || m.External.Name != "Matte Charcoal" {
		t.Errorf("got %s filament=%v", m.Kind, m.Filament)
	}
}

func TestAlreadyImported(t *testing.T) {
	env := bambuddyEnv(t)
	enc := spoolman.ExtraString
	env.Spools = []spoolman.Spool{
		{ID: 50, Extra: map[string]string{FieldOrderNumber: enc("X1"), FieldOrderLine: enc("line1")}},
		{ID: 51, Extra: map[string]string{FieldOrderNumber: enc("X1"), FieldOrderLine: enc("line1")}},
		{ID: 52, Extra: map[string]string{FieldOrderNumber: enc("X2"), FieldOrderLine: enc("line1")}},
	}
	it := plan.Item{Title: "x", Brand: p("Bambu Lab"), Material: p("PLA"), Colors: colors("Black"), Quantity: p(3)}
	res, _ := Resolve(prep(t, order(it)), env, Options{})
	got := []bool{}
	for _, r := range res.Orders[0].Rows {
		got = append(got, r.Imported)
	}
	if len(got) != 3 || !got[0] || !got[1] || got[2] || res.ToCreate() != 1 {
		t.Errorf("imported flags %v, to create %d", got, res.ToCreate())
	}
}

func TestSplitPrice(t *testing.T) {
	for _, tc := range []struct {
		total float64
		n     int
		want  []float64
	}{
		{10, 3, []float64{3.33, 3.33, 3.34}},
		{85.90, 10, []float64{8.59, 8.59, 8.59, 8.59, 8.59, 8.59, 8.59, 8.59, 8.59, 8.59}},
		{19.99, 1, []float64{19.99}},
		{0.05, 2, []float64{0.02, 0.03}},
	} {
		got := splitPrice(&tc.total, tc.n)
		sum := 0.0
		for i, g := range got {
			if *g != tc.want[i] {
				t.Errorf("%v/%d [%d] = %v, want %v", tc.total, tc.n, i, *g, tc.want[i])
			}
			sum += *g
		}
		if d := sum - tc.total; d > 0.001 || d < -0.001 {
			t.Errorf("%v/%d sums to %v", tc.total, tc.n, sum)
		}
	}
	if got := splitPrice(nil, 3); got[0] != nil {
		t.Error("nil total should give nil prices")
	}
}

func TestMixedPackColourOrder(t *testing.T) {
	it := plan.Item{Title: "x", Brand: p("SUNLU"), Material: p("PLA+"), SpoolsPerPack: p(2), Quantity: p(2), Colors: colors("Black", "White")}
	res, _ := Resolve(prep(t, order(it)), &Env{Catalog: catalog(t)}, Options{})
	var got []string
	for _, r := range res.Orders[0].Rows {
		got = append(got, r.Color.Name)
	}
	if strings.Join(got, ",") != "Black,White,Black,White" {
		t.Errorf("got %v", got)
	}
}

func TestNormalise(t *testing.T) {
	for in, want := range map[string]string{"pla plus": "PLA+", "PLA+": "PLA+", "PLA Pro": "PLA+", "PET-G": "PETG", "petg": "PETG", "PLA CF": "PLA-CF", "TPU 95A": "TPU-95A"} {
		if got := Material(in); got != want {
			t.Errorf("Material(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"SUNLU": "sunlu", "Bambu Lab": "bambulab", "BambuLab": "bambulab", "Bambu": "bambulab", "eSUN": "esun"} {
		if got := VendorKey(in); got != want {
			t.Errorf("VendorKey(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ExpectedName("bambulab", "Basic", "Jade White"); got != "jade white" {
		t.Errorf("ExpectedName basic = %q", got)
	}
	if got := ExpectedName("sunlu", "Silk 2.0", "Gold"); got != "silk 2.0 gold" {
		t.Errorf("ExpectedName silk = %q", got)
	}
	if got := NameKey("High Speed Matte - Green"); got != "high speed matte green" {
		t.Errorf("NameKey = %q", got)
	}
}
