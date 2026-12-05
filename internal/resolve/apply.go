package resolve

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/spoolman"
)

// Creator is the part of the Spoolman client Apply needs.
type Creator interface {
	CreateVendor(context.Context, spoolman.NewVendor) (spoolman.Vendor, error)
	CreateFilament(context.Context, spoolman.NewFilament) (spoolman.Filament, error)
	CreateSpool(context.Context, spoolman.NewSpool) (spoolman.Spool, error)
}

// Created records what Apply wrote.
type Created struct {
	Vendors   []spoolman.Vendor   `json:"vendors"`
	Filaments []spoolman.Filament `json:"filaments"`
	Spools    []CreatedSpool      `json:"spools"`
}

// CreatedSpool is a new spool and the order line it came from.
type CreatedSpool struct {
	ID          int    `json:"id"`
	FilamentID  int    `json:"filament_id"`
	OrderNumber string `json:"order_number"`
	OrderLine   string `json:"order_line"`
}

// ApplyOptions are the per-spool settings.
type ApplyOptions struct {
	Location string
	Progress func(CreatedSpool)
}

// Apply creates the vendors, filaments and spools in a resolved plan. It
// stops at the first error and returns what it created so far; re-running
// is safe because created spools are counted as already imported.
func Apply(ctx context.Context, c Creator, env *Env, res *Result, opt ApplyOptions) (*Created, error) {
	if res.NeedsReview() {
		return nil, fmt.Errorf("plan needs review; nothing created")
	}
	out := &Created{}
	vendors := map[string]spoolman.Vendor{}
	for _, v := range env.Vendors {
		vendors[VendorKey(v.Name)] = v
	}
	filaments := map[string]spoolman.Filament{} // by Match.key

	vendorFor := func(name string, ext *spoolman.ExternalFilament) (spoolman.Vendor, error) {
		k := VendorKey(name)
		if v, ok := vendors[k]; ok {
			return v, nil
		}
		nv := spoolman.NewVendor{Name: name}
		if ext != nil {
			nv.ExternalID = &ext.Manufacturer
			nv.EmptySpoolWeight = ext.SpoolWeight
		}
		v, err := c.CreateVendor(ctx, nv)
		if err != nil {
			return v, err
		}
		vendors[k] = v
		out.Vendors = append(out.Vendors, v)
		return v, nil
	}

	filamentFor := func(m *Match) (spoolman.Filament, error) {
		if m.Filament != nil {
			return *m.Filament, nil
		}
		if f, ok := filaments[m.key]; ok {
			return f, nil
		}
		v, err := vendorFor(m.VendorName, m.External)
		if err != nil {
			return spoolman.Filament{}, err
		}
		var nf spoolman.NewFilament
		if e := m.External; e != nil {
			nf = fromCatalog(e)
		} else {
			nf = *m.New
		}
		nf.VendorID = v.ID
		f, err := c.CreateFilament(ctx, nf)
		if err != nil {
			return f, err
		}
		filaments[m.key] = f
		out.Filaments = append(out.Filaments, f)
		return f, nil
	}

	for _, o := range res.Orders {
		orderNo := plan.Str(o.Order.OrderNumber)
		comment := Comment(o.Order)
		for _, r := range o.Rows {
			if r.Imported {
				continue
			}
			f, err := filamentFor(r.Match)
			if err != nil {
				return out, err
			}
			ns := spoolman.NewSpool{
				FilamentID:    f.ID,
				Price:         r.Price,
				InitialWeight: &r.WeightG,
				SpoolWeight:   spoolWeight(f, r.Match.External),
				Comment:       &comment,
				Extra: map[string]string{
					FieldOrderNumber: spoolman.ExtraString(orderNo),
					FieldOrderLine:   spoolman.ExtraString(r.LineKey),
					FieldSource:      spoolman.ExtraString(o.Order.Source),
				},
			}
			if opt.Location != "" {
				ns.Location = &opt.Location
			}
			s, err := c.CreateSpool(ctx, ns)
			if err != nil {
				return out, err
			}
			cs := CreatedSpool{ID: s.ID, FilamentID: f.ID, OrderNumber: orderNo, OrderLine: r.LineKey}
			out.Spools = append(out.Spools, cs)
			if opt.Progress != nil {
				opt.Progress(cs)
			}
		}
	}
	return out, nil
}

func fromCatalog(e *spoolman.ExternalFilament) spoolman.NewFilament {
	w := e.Weight
	nf := spoolman.NewFilament{
		Name:                 e.Name,
		Material:             e.Material,
		Density:              e.Density,
		Diameter:             e.Diameter,
		Weight:               &w,
		SpoolWeight:          e.SpoolWeight,
		SettingsExtruderTemp: e.ExtruderTemp,
		SettingsBedTemp:      e.BedTemp,
		ExternalID:           &e.ID,
	}
	if e.ColorHex != nil {
		h := normHex(*e.ColorHex)
		nf.ColorHex = &h
	}
	if len(e.ColorHexes) > 0 {
		hs := make([]string, len(e.ColorHexes))
		for i, h := range e.ColorHexes {
			hs[i] = normHex(h)
		}
		j := strings.Join(hs, ",")
		nf.MultiColorHexes = &j
		nf.ColorHex = nil
		d := "coaxial"
		nf.MultiColorDirection = &d
	}
	return nf
}

func spoolWeight(f spoolman.Filament, e *spoolman.ExternalFilament) *float64 {
	switch {
	case f.SpoolWeight != nil:
		return f.SpoolWeight
	case e != nil && e.SpoolWeight != nil:
		return e.SpoolWeight
	case f.Vendor != nil && f.Vendor.EmptySpoolWeight != nil:
		return f.Vendor.EmptySpoolWeight
	}
	return nil
}

// Comment is the spool comment: "Amazon order 111-…, 11 Nov 2026".
func Comment(o plan.Order) string {
	src := map[string]string{"amazon": "Amazon order", "bambu": "Bambu Lab store order"}[o.Source]
	if src == "" {
		src = "Order"
	}
	s := src + " " + plan.Str(o.OrderNumber)
	if d, err := time.Parse("2006-01-02", plan.Str(o.OrderDate)); err == nil {
		s += ", " + d.Format("2 Jan 2006")
	}
	return s + " (spoolctl)"
}
