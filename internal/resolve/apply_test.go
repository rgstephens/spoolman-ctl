package resolve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/spoolman"
)

// fakeSpoolman is an in-memory Spoolman serving the endpoints Apply and
// Resolve use, so the full import runs end to end over HTTP.
type fakeSpoolman struct {
	mu        sync.Mutex
	vendors   []spoolman.Vendor
	filaments []spoolman.Filament
	spools    []spoolman.Spool
	catalog   []spoolman.ExternalFilament
	failAfter int // fail spool creation after this many spools (0 = never)
}

func (f *fakeSpoolman) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch r.Method + " " + path {
	case "GET /vendor":
		send(f.vendors)
	case "GET /filament":
		send(f.filaments)
	case "GET /spool":
		send(f.spools)
	case "GET /external/filament":
		send(f.catalog)
	case "POST /vendor":
		var nv spoolman.NewVendor
		_ = json.NewDecoder(r.Body).Decode(&nv)
		v := spoolman.Vendor{ID: 100 + len(f.vendors), Name: nv.Name, EmptySpoolWeight: nv.EmptySpoolWeight, ExternalID: nv.ExternalID}
		f.vendors = append(f.vendors, v)
		send(v)
	case "POST /filament":
		var nf spoolman.NewFilament
		_ = json.NewDecoder(r.Body).Decode(&nf)
		var vendor *spoolman.Vendor
		for i := range f.vendors {
			if f.vendors[i].ID == nf.VendorID {
				vendor = &f.vendors[i]
			}
		}
		fl := spoolman.Filament{ID: 200 + len(f.filaments), Name: &nf.Name, Vendor: vendor, Material: &nf.Material,
			Density: nf.Density, Diameter: nf.Diameter, Weight: nf.Weight, SpoolWeight: nf.SpoolWeight, ColorHex: nf.ColorHex, ExternalID: nf.ExternalID}
		f.filaments = append(f.filaments, fl)
		send(fl)
	case "POST /spool":
		if f.failAfter > 0 && len(f.spools) >= f.failAfter {
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
			return
		}
		var ns spoolman.NewSpool
		_ = json.NewDecoder(r.Body).Decode(&ns)
		s := spoolman.Spool{ID: 300 + len(f.spools), Extra: ns.Extra}
		for _, fl := range f.filaments {
			if fl.ID == ns.FilamentID {
				s.Filament = fl
			}
		}
		f.spools = append(f.spools, s)
		send(s)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeSpoolman) env(t *testing.T, c *spoolman.Client) *Env {
	t.Helper()
	ctx := context.Background()
	env := &Env{}
	var err error
	if env.Vendors, err = c.Vendors(ctx); err != nil {
		t.Fatal(err)
	}
	if env.Filaments, err = c.Filaments(ctx); err != nil {
		t.Fatal(err)
	}
	if env.Spools, err = c.Spools(ctx); err != nil {
		t.Fatal(err)
	}
	if env.Catalog, err = c.ExternalFilaments(ctx); err != nil {
		t.Fatal(err)
	}
	return env
}

func TestApplyEndToEnd(t *testing.T) {
	be := bambuddyEnv(t)
	fake := &fakeSpoolman{vendors: be.Vendors, filaments: be.Filaments, catalog: be.Catalog}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	c, err := spoolman.New(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	pl := &plan.Plan{Version: 1, Orders: []plan.Order{{
		Source: "amazon", OrderNumber: p("111-0000000-0000001"), OrderDate: p("2026-11-11"),
		Items: []plan.Item{
			{Title: "SUNLU PLA+2.0 Black 4-Pack", ASIN: p("B0TEST0001"), Brand: p("SUNLU"), Material: p("PLA+"), ProductLine: p("2.0"),
				SpoolsPerPack: p(4), LineTotal: p(59.99), Colors: colors("Black")},
			{Title: "Bambu PLA Basic", Brand: p("Bambu Lab"), Material: p("PLA"), ProductLine: p("Basic"), Colors: colors("Black", "Cyan"), LineTotal: p(20.0)},
		},
	}}}
	prep(t, pl)

	run := func() (*Created, error) {
		res, err := Resolve(pl, fake.env(t, c), Options{})
		if err != nil {
			t.Fatal(err)
		}
		return Apply(context.Background(), c, fake.env(t, c), res, ApplyOptions{Location: "Shelf A"})
	}

	// First run fails part way: two spools in.
	fake.failAfter = 2
	got, err := run()
	if err == nil || len(got.Spools) != 2 {
		t.Fatalf("want failure after 2 spools, got %v, %d spools", err, len(got.Spools))
	}

	// Second run finishes only the missing spools.
	fake.failAfter = 0
	got, err = run()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Spools) != 4 {
		t.Errorf("second run created %d spools, want 4", len(got.Spools))
	}
	if len(fake.spools) != 6 {
		t.Fatalf("server has %d spools, want 6", len(fake.spools))
	}
	// One vendor (Sunlu) and two filaments (2.0 Black, Cyan) are new; Black reuses #2.
	if len(fake.vendors) != 2 || fake.vendors[1].Name != "Sunlu" {
		t.Errorf("vendors %+v", fake.vendors)
	}
	if len(fake.filaments) != 6 {
		t.Errorf("filaments: %d, want 6", len(fake.filaments))
	}
	var bambuBlack int
	for _, s := range fake.spools {
		if spoolman.ExtraValue(s.Extra[FieldOrderNumber]) != "111-0000000-0000001" || spoolman.ExtraValue(s.Extra[FieldSource]) != "amazon" {
			t.Errorf("spool %d extra %v", s.ID, s.Extra)
		}
		if s.Filament.ID == 2 {
			bambuBlack++
		}
	}
	if bambuBlack != 1 {
		t.Errorf("Bambu black should reuse filament #2 once, got %d", bambuBlack)
	}

	// Third run: nothing to do.
	res, _ := Resolve(pl, fake.env(t, c), Options{})
	if res.ToCreate() != 0 {
		t.Errorf("third run would create %d", res.ToCreate())
	}
}

func TestApplyRefusesReview(t *testing.T) {
	it := plan.Item{Title: "x", Brand: p("SUNLU"), Material: p("PETG"), Colors: colors("Olive Green")}
	res, _ := Resolve(prep(t, order(it)), &Env{Catalog: catalog(t)}, Options{})
	if _, err := Apply(context.Background(), nil, &Env{}, res, ApplyOptions{}); err == nil {
		t.Fatal("Apply should refuse a plan that needs review")
	}
}

func TestComment(t *testing.T) {
	o := plan.Order{Source: "bambu", OrderNumber: p("us1"), OrderDate: p("2026-11-20")}
	if got := Comment(o); got != "Bambu Lab store order us1, 20 Nov 2026 (spoolctl)" {
		t.Errorf("Comment = %q", got)
	}
}
