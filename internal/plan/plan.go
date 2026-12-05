// Package plan defines the structured order plan that spoolctl applies to
// Spoolman, its JSON Schema, and validation.
package plan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// Version is the plan format version this build reads and writes.
const Version = 1

// Defaults applied when a plan leaves a field empty.
const (
	DefaultDiameter = 1.75
	DefaultWeight   = 1000.0
)

// Plan is a list of orders.
type Plan struct {
	Version int     `json:"version"`
	Orders  []Order `json:"orders"`
}

// Order is one purchase.
type Order struct {
	Source      string  `json:"source"` // amazon, bambu, other
	OrderNumber *string `json:"order_number"`
	OrderDate   *string `json:"order_date"` // YYYY-MM-DD
	Currency    *string `json:"currency"`
	Items       []Item  `json:"items"`
	// IgnoredItems are purchased items that are not filament, shown in the review.
	IgnoredItems []string `json:"ignored_items,omitempty"`
}

// Item is one line on an order.
type Item struct {
	Title         string   `json:"title"`
	ASIN          *string  `json:"asin"`
	SKU           *string  `json:"sku"`
	Brand         *string  `json:"brand"`
	Material      *string  `json:"material"`
	ProductLine   *string  `json:"product_line"`
	DiameterMM    *float64 `json:"diameter_mm"`
	NetWeightG    *float64 `json:"net_weight_g"`
	SpoolsPerPack *int     `json:"spools_per_pack"`
	Quantity      *int     `json:"quantity"`
	LineTotal     *float64 `json:"line_total"`
	Colors        []Color  `json:"colors"`
	FilamentID    *int     `json:"filament_id,omitempty"`
	ExternalID    *string  `json:"external_id,omitempty"`
}

// Color is one colour in an item. Code is a vendor colour code (e.g. Bambu 10101).
type Color struct {
	Name string  `json:"name"`
	Hex  *string `json:"hex"`
	Code *string `json:"code"`
}

// Read decodes a plan, rejecting unknown fields so typos in hand-edited plans surface.
func Read(r io.Reader) (*Plan, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var p Plan
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("plan: %w", err)
	}
	return &p, nil
}

// Parse decodes a plan from bytes.
func Parse(b []byte) (*Plan, error) { return Read(bytes.NewReader(b)) }

// Overrides are values supplied on the command line.
type Overrides struct {
	OrderNumber string
	OrderDate   string
	NoOrder     bool
	Today       time.Time
}

// ApplyDefaults fills defaults and command-line overrides in place.
// It must run before Validate.
func (p *Plan) ApplyDefaults(o Overrides) {
	if p.Version == 0 {
		p.Version = Version
	}
	for oi := range p.Orders {
		ord := &p.Orders[oi]
		if ord.Source == "" {
			ord.Source = "other"
		}
		if o.OrderNumber != "" {
			ord.OrderNumber = ptr(o.OrderNumber)
		}
		if o.OrderDate != "" {
			ord.OrderDate = ptr(o.OrderDate)
		}
		if blank(ord.OrderDate) {
			ord.OrderDate = ptr(o.Today.Format("2006-01-02"))
		}
		for ii := range ord.Items {
			it := &ord.Items[ii]
			if it.DiameterMM == nil {
				it.DiameterMM = ptr(DefaultDiameter)
			}
			if it.NetWeightG == nil {
				it.NetWeightG = ptr(DefaultWeight)
			}
			if it.SpoolsPerPack == nil {
				n := len(it.Colors)
				if n == 0 {
					n = 1
				}
				it.SpoolsPerPack = ptr(n)
			}
			if it.Quantity == nil {
				it.Quantity = ptr(1)
			}
		}
		if blank(ord.OrderNumber) && o.NoOrder {
			ord.OrderNumber = ptr(SyntheticOrderID(*ord))
		}
	}
}

// Error is a validation problem with a JSON path.
type Error struct {
	Path string
	Msg  string
}

func (e Error) Error() string { return e.Path + ": " + e.Msg }

// Errors is a list of validation problems.
type Errors []Error

func (es Errors) Error() string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Error()
	}
	return strings.Join(parts, "\n")
}

// Validate checks the rules in SPEC.md §4. Call ApplyDefaults first.
func (p *Plan) Validate() error {
	var errs Errors
	add := func(path, format string, a ...any) {
		errs = append(errs, Error{Path: path, Msg: fmt.Sprintf(format, a...)})
	}
	if p.Version != Version {
		add("version", "unsupported version %d (want %d)", p.Version, Version)
	}
	if len(p.Orders) == 0 {
		add("orders", "no orders")
	}
	for oi, ord := range p.Orders {
		op := fmt.Sprintf("orders[%d]", oi)
		switch ord.Source {
		case "amazon", "bambu", "other":
		default:
			add(op+".source", "must be amazon, bambu or other, got %q", ord.Source)
		}
		if blank(ord.OrderNumber) {
			add(op+".order_number", "missing: pass --order <number>, or --no-order to use a synthetic id")
		}
		if ord.OrderDate != nil {
			if _, err := time.Parse("2006-01-02", *ord.OrderDate); err != nil {
				add(op+".order_date", "must be YYYY-MM-DD, got %q", *ord.OrderDate)
			}
		}
		if len(ord.Items) == 0 {
			add(op+".items", "no items")
		}
		for ii, it := range ord.Items {
			ip := fmt.Sprintf("%s.items[%d]", op, ii)
			if blank(it.Brand) && it.FilamentID == nil && it.ExternalID == nil {
				add(ip+".brand", "missing")
			}
			if blank(it.Material) && it.FilamentID == nil && it.ExternalID == nil {
				add(ip+".material", "missing")
			}
			if *it.SpoolsPerPack < 1 {
				add(ip+".spools_per_pack", "must be at least 1")
			}
			if *it.Quantity < 1 {
				add(ip+".quantity", "must be at least 1")
			}
			if *it.NetWeightG <= 0 {
				add(ip+".net_weight_g", "must be positive")
			}
			if it.LineTotal != nil && *it.LineTotal < 0 {
				add(ip+".line_total", "must not be negative")
			}
			n := len(it.Colors)
			if n == 0 && it.FilamentID == nil && it.ExternalID == nil {
				add(ip+".colors", "missing")
			} else if n > 1 && n != *it.SpoolsPerPack {
				add(ip+".colors", "has %d colours but spools_per_pack is %d; give 1 colour or one per spool", n, *it.SpoolsPerPack)
			}
			for ci, c := range it.Colors {
				if strings.TrimSpace(c.Name) == "" {
					add(fmt.Sprintf("%s.colors[%d].name", ip, ci), "missing")
				}
				if c.Hex != nil && !isHex(*c.Hex) {
					add(fmt.Sprintf("%s.colors[%d].hex", ip, ci), "must be 6 hex digits, got %q", *c.Hex)
				}
			}
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// LineKey identifies an item within its order for duplicate detection:
// the ASIN, else the SKU, else "line<N>" (1-based).
func (it Item) LineKey(index int) string {
	switch {
	case !blank(it.ASIN):
		return strings.TrimSpace(*it.ASIN)
	case !blank(it.SKU):
		return strings.TrimSpace(*it.SKU)
	default:
		return fmt.Sprintf("line%d", index+1)
	}
}

// Str returns the value of a string pointer, or "".
func Str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func blank(s *string) bool { return s == nil || strings.TrimSpace(*s) == "" }

func isHex(s string) bool {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

func ptr[T any](v T) *T { return &v }
