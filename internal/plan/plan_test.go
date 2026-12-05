package plan

import (
	"strings"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

func TestValidateRules(t *testing.T) {
	cases := []struct {
		name, json, wantErr string
		o                   Overrides
	}{
		{"ok", `{"version":1,"orders":[{"source":"amazon","order_number":"1","items":[{"title":"t","brand":"SUNLU","material":"PLA","colors":[{"name":"Black"}]}]}]}`, "", Overrides{}},
		{"missing order", `{"version":1,"orders":[{"source":"amazon","items":[{"title":"t","brand":"SUNLU","material":"PLA","colors":[{"name":"Black"}]}]}]}`, "order_number: missing", Overrides{}},
		{"order flag", `{"version":1,"orders":[{"source":"amazon","items":[{"title":"t","brand":"SUNLU","material":"PLA","colors":[{"name":"Black"}]}]}]}`, "", Overrides{OrderNumber: "A1"}},
		{"no-order", `{"version":1,"orders":[{"source":"amazon","items":[{"title":"t","brand":"SUNLU","material":"PLA","colors":[{"name":"Black"}]}]}]}`, "", Overrides{NoOrder: true}},
		{"colour count", `{"version":1,"orders":[{"source":"other","order_number":"1","items":[{"title":"t","brand":"S","material":"PLA","spools_per_pack":3,"colors":[{"name":"A"},{"name":"B"}]}]}]}`, "has 2 colours but spools_per_pack is 3", Overrides{}},
		{"bad hex", `{"version":1,"orders":[{"source":"other","order_number":"1","items":[{"title":"t","brand":"S","material":"PLA","colors":[{"name":"A","hex":"zz"}]}]}]}`, "6 hex digits", Overrides{}},
		{"bad source", `{"version":1,"orders":[{"source":"ebay","order_number":"1","items":[{"title":"t","brand":"S","material":"PLA","colors":[{"name":"A"}]}]}]}`, "source", Overrides{}},
		{"bad date", `{"version":1,"orders":[{"source":"other","order_number":"1","order_date":"Nov 11","items":[{"title":"t","brand":"S","material":"PLA","colors":[{"name":"A"}]}]}]}`, "YYYY-MM-DD", Overrides{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pl, err := Parse([]byte(tc.json))
			if err != nil {
				t.Fatal(err)
			}
			tc.o.Today = today
			pl.ApplyDefaults(tc.o)
			err = pl.Validate()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("got %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestDefaults(t *testing.T) {
	pl, _ := Parse([]byte(`{"version":1,"orders":[{"source":"other","order_number":"1","items":[{"title":"t","brand":"S","material":"PLA","colors":[{"name":"A"},{"name":"B"}]}]}]}`))
	pl.ApplyDefaults(Overrides{Today: today})
	it := pl.Orders[0].Items[0]
	if *it.SpoolsPerPack != 2 || *it.Quantity != 1 || *it.NetWeightG != 1000 || *it.DiameterMM != 1.75 {
		t.Errorf("defaults: %+v", it)
	}
	if *pl.Orders[0].OrderDate != "2026-12-04" {
		t.Errorf("date %v", *pl.Orders[0].OrderDate)
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	if _, err := Parse([]byte(`{"version":1,"orders":[],"oops":1}`)); err == nil {
		t.Fatal("want error for unknown field")
	}
}

func TestSyntheticOrderIDStable(t *testing.T) {
	mk := func() *Plan {
		pl, _ := Parse([]byte(`{"version":1,"orders":[{"source":"other","items":[{"title":"SUNLU PLA+","brand":"SUNLU","material":"PLA+","colors":[{"name":"Black"}]}]}]}`))
		pl.ApplyDefaults(Overrides{NoOrder: true, Today: today})
		return pl
	}
	a, b := *mk().Orders[0].OrderNumber, *mk().Orders[0].OrderNumber
	if a != b || !strings.HasPrefix(a, "manual-2026-12-04-") || len(a) != len("manual-2026-12-04-")+8 {
		t.Errorf("ids %q %q", a, b)
	}
}

func TestLineKey(t *testing.T) {
	s := "B0ABC"
	if (Item{ASIN: &s}).LineKey(0) != "B0ABC" || (Item{}).LineKey(2) != "line3" {
		t.Error("LineKey")
	}
}

func TestSchemaParses(t *testing.T) {
	if Schema()["type"] != "object" {
		t.Error("schema")
	}
}
