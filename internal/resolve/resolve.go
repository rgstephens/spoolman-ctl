// Package resolve turns a plan into the list of spools to create: it expands
// packs, splits prices, matches filaments and drops spools already imported.
// It does no writes; see Apply for that.
package resolve

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
	"github.com/rgstephens/spoolman-ctl/internal/spoolman"
)

// Extra field keys spoolctl writes on spools.
const (
	FieldOrderNumber = "order_number"
	FieldOrderLine   = "order_line"
	FieldSource      = "source"
)

// Env is the Spoolman state matching runs against.
type Env struct {
	Vendors   []spoolman.Vendor
	Filaments []spoolman.Filament
	Spools    []spoolman.Spool
	Catalog   []spoolman.ExternalFilament
}

// Options change how unmatched items are treated.
type Options struct {
	AllowNew bool // create filaments that match nothing
}

// Kind is how a spool's filament was found.
type Kind string

const (
	KindPinned    Kind = "pinned"    // filament_id in the plan
	KindExisting  Kind = "existing"  // an existing Spoolman filament
	KindCatalog   Kind = "catalog"   // create from a catalogue entry
	KindNew       Kind = "new"       // create from the plan (--allow-new)
	KindAmbiguous Kind = "ambiguous" // several existing filaments fit
	KindNoMatch   Kind = "nomatch"   // nothing fits
)

// Match is the filament for one colour of one line.
type Match struct {
	Kind       Kind                       `json:"kind"`
	Filament   *spoolman.Filament         `json:"filament,omitempty"`
	External   *spoolman.ExternalFilament `json:"external,omitempty"`
	New        *spoolman.NewFilament      `json:"new,omitempty"`
	VendorName string                     `json:"vendor"`
	Name       string                     `json:"name"`
	Candidates []string                   `json:"candidates,omitempty"`
	// key identifies the filament to create, so rows that need the same new
	// filament share it.
	key string
}

// NeedsReview reports whether the match blocks the import.
func (m *Match) NeedsReview() bool { return m.Kind == KindAmbiguous || m.Kind == KindNoMatch }

// Row is one physical spool.
type Row struct {
	Item     int        `json:"item"` // index into the order's items
	LineKey  string     `json:"order_line"`
	Seq      int        `json:"seq"` // 1-based position within the line
	Color    plan.Color `json:"color"`
	Vendor   string     `json:"vendor"`
	Material string     `json:"material"`
	WeightG  float64    `json:"weight_g"`
	Price    *float64   `json:"price"`
	Match    *Match     `json:"match"`
	Imported bool       `json:"already_imported"`
}

// OrderResult is one resolved order.
type OrderResult struct {
	Order plan.Order `json:"order"`
	Rows  []Row      `json:"spools"`
}

// Result is a resolved plan.
type Result struct {
	Orders []OrderResult `json:"orders"`
}

// ToCreate counts the spools that would be created.
func (r *Result) ToCreate() int {
	n := 0
	for _, o := range r.Orders {
		for _, row := range o.Rows {
			if !row.Imported {
				n++
			}
		}
	}
	return n
}

// NeedsReview reports whether any spool still to be created has no usable match.
func (r *Result) NeedsReview() bool {
	for _, o := range r.Orders {
		for _, row := range o.Rows {
			if !row.Imported && row.Match.NeedsReview() {
				return true
			}
		}
	}
	return false
}

// Resolve expands, prices, matches and deduplicates a validated plan.
func Resolve(p *plan.Plan, env *Env, opt Options) (*Result, error) {
	idx := newIndex(env)
	res := &Result{}
	for _, ord := range p.Orders {
		or := OrderResult{Order: ord}
		orderNo := plan.Str(ord.OrderNumber)
		for ii, it := range ord.Items {
			lineKey := it.LineKey(ii)
			if len(it.Colors) == 0 { // pinned filament: the colour comes from it
				it.Colors = []plan.Color{{}}
			}
			rows, err := expand(it, ii, lineKey)
			if err != nil {
				return nil, err
			}
			matches := map[int]*Match{} // by colour index
			for ri := range rows {
				ci := colorIndex(it, ri)
				m, ok := matches[ci]
				if !ok {
					m = idx.match(it, it.Colors[ci], opt)
					matches[ci] = m
				}
				rows[ri].Match = m
				rows[ri].Vendor = m.VendorName
			}
			done := idx.imported(orderNo, lineKey)
			for ri := range rows {
				rows[ri].Imported = ri < done
			}
			or.Rows = append(or.Rows, rows...)
		}
		res.Orders = append(res.Orders, or)
	}
	return res, nil
}

// expand turns an item into one row per spool, with prices split so the
// line adds up to the cent: every spool gets the floor share and the last
// one takes the leftover cents.
func expand(it plan.Item, ii int, lineKey string) ([]Row, error) {
	n := *it.Quantity * *it.SpoolsPerPack
	if n > 500 {
		return nil, fmt.Errorf("%q expands to %d spools; check quantity and spools_per_pack", it.Title, n)
	}
	prices := splitPrice(it.LineTotal, n)
	mat, _ := splitMaterialVersion(Material(plan.Str(it.Material)))
	rows := make([]Row, n)
	for i := range rows {
		rows[i] = Row{
			Item:     ii,
			LineKey:  lineKey,
			Seq:      i + 1,
			Color:    it.Colors[colorIndex(it, i)],
			Material: mat,
			WeightG:  *it.NetWeightG,
			Price:    prices[i],
		}
	}
	return rows, nil
}

// colorIndex is the colour of the i-th spool of a line: packs repeat the
// colour list, one colour per spool.
func colorIndex(it plan.Item, i int) int {
	if len(it.Colors) <= 1 {
		return 0
	}
	return i % *it.SpoolsPerPack
}

func splitPrice(total *float64, n int) []*float64 {
	out := make([]*float64, n)
	if total == nil || n == 0 {
		return out
	}
	cents := int64(math.Round(*total * 100))
	base := cents / int64(n)
	for i := range out {
		c := base
		if i == n-1 {
			c = cents - base*int64(n-1)
		}
		v := float64(c) / 100
		out[i] = &v
	}
	return out
}

type index struct {
	env     *Env
	vendors map[string]spoolman.Vendor              // by VendorKey
	catalog map[string][]*spoolman.ExternalFilament // by vendorKey|material
	extByID map[string]*spoolman.ExternalFilament
	filByID map[int]*spoolman.Filament
	imports map[string]int // order|line → spool count
}

func newIndex(env *Env) *index {
	x := &index{
		env:     env,
		vendors: map[string]spoolman.Vendor{},
		catalog: map[string][]*spoolman.ExternalFilament{},
		extByID: map[string]*spoolman.ExternalFilament{},
		filByID: map[int]*spoolman.Filament{},
		imports: map[string]int{},
	}
	for _, v := range env.Vendors {
		x.vendors[VendorKey(v.Name)] = v
	}
	for i := range env.Catalog {
		e := &env.Catalog[i]
		k := VendorKey(e.Manufacturer) + "|" + Material(e.Material)
		x.catalog[k] = append(x.catalog[k], e)
		x.extByID[e.ID] = e
	}
	for i := range env.Filaments {
		x.filByID[env.Filaments[i].ID] = &env.Filaments[i]
	}
	for _, s := range env.Spools {
		if o := spoolman.ExtraValue(s.Extra[FieldOrderNumber]); o != "" {
			x.imports[o+"|"+spoolman.ExtraValue(s.Extra[FieldOrderLine])]++
		}
	}
	return x
}

func (x *index) imported(order, line string) int { return x.imports[order+"|"+line] }

// match finds the filament for one colour of an item (SPEC.md §5).
func (x *index) match(it plan.Item, c plan.Color, opt Options) *Match {
	if it.FilamentID != nil {
		f, ok := x.filByID[*it.FilamentID]
		if !ok {
			return &Match{Kind: KindNoMatch, Candidates: []string{fmt.Sprintf("filament_id %d does not exist", *it.FilamentID)}}
		}
		return &Match{Kind: KindPinned, Filament: f, VendorName: vendorName(f), Name: plan.Str(f.Name)}
	}

	vkey := VendorKey(plan.Str(it.Brand))
	mat, ver := splitMaterialVersion(Material(plan.Str(it.Material)))
	line := plan.Str(it.ProductLine)
	if ver != "" && !strings.Contains(NameKey(line), ver) {
		line = strings.TrimSpace(ver + " " + line)
	}
	want := ExpectedName(vkey, line, c.Name)
	dia, wt := *it.DiameterMM, *it.NetWeightG

	// Catalogue entry: pinned external_id, else exact name.
	var ext *spoolman.ExternalFilament
	var extCands []*spoolman.ExternalFilament
	if it.ExternalID != nil {
		e, ok := x.extByID[*it.ExternalID]
		if !ok {
			return &Match{Kind: KindNoMatch, Candidates: []string{fmt.Sprintf("external_id %q is not in the catalogue", *it.ExternalID)}}
		}
		ext = e
		vkey, mat, want, dia, wt = VendorKey(e.Manufacturer), Material(e.Material), NameKey(e.Name), e.Diameter, e.Weight
	} else {
		for _, e := range x.catalog[vkey+"|"+mat] {
			if near(e.Diameter, dia) && near(e.Weight, wt) && NameKey(e.Name) == want {
				extCands = append(extCands, e)
			}
		}
		if len(extCands) == 1 {
			ext = extCands[0]
		}
	}

	vname := x.vendorDisplay(vkey, plan.Str(it.Brand), ext)
	m := &Match{VendorName: vname, Name: want}

	// Existing filaments.
	hex := normHex(plan.Str(c.Hex))
	if ext != nil && ext.ColorHex != nil {
		hex = normHex(*ext.ColorHex)
	}
	// Words an existing filament's name may use when it is matched by colour
	// code alone (Bambuddy names Bambu filaments "PLA Basic").
	allowed := strings.Join([]string{mat, line, c.Name}, " ")
	var hits []*spoolman.Filament
	for i := range x.env.Filaments {
		f := &x.env.Filaments[i]
		if f.Vendor == nil || VendorKey(f.Vendor.Name) != vkey || Material(plan.Str(f.Material)) != mat {
			continue
		}
		if !near(f.Diameter, dia) || (f.Weight != nil && !near(*f.Weight, wt)) {
			continue
		}
		name := NameKey(plan.Str(f.Name))
		switch {
		case ext != nil && f.ExternalID != nil && *f.ExternalID == ext.ID:
		case name == want:
		case hex != "" && f.ColorHex != nil && normHex(*f.ColorHex) == hex && hasWords(allowed, name):
		default:
			continue
		}
		hits = append(hits, f)
	}
	switch {
	case len(hits) == 1:
		m.Kind, m.Filament, m.Name = KindExisting, hits[0], plan.Str(hits[0].Name)
		return m
	case len(hits) > 1:
		m.Kind = KindAmbiguous
		for _, f := range hits {
			m.Candidates = append(m.Candidates, describeFilament(f))
		}
		return m
	}

	if len(extCands) > 1 {
		m.Kind = KindAmbiguous
		for _, e := range extCands {
			m.Candidates = append(m.Candidates, "external_id "+e.ID)
		}
		return m
	}
	if ext != nil {
		m.Kind, m.External, m.Name, m.key = KindCatalog, ext, ext.Name, "ext:"+ext.ID
		return m
	}

	if opt.AllowNew {
		name := titleName(line, c.Name)
		nf := &spoolman.NewFilament{
			Name:     name,
			Material: mat,
			Density:  Density(mat),
			Diameter: dia,
			Weight:   &wt,
		}
		if hex != "" {
			nf.ColorHex = &hex
		}
		m.Kind, m.New, m.Name = KindNew, nf, name
		m.key = fmt.Sprintf("new:%s|%s|%s|%g|%g|%s", vkey, mat, NameKey(name), dia, wt, hex)
		return m
	}

	m.Kind, m.Name = KindNoMatch, titleName(line, c.Name)
	m.Candidates = x.near(vkey, mat, c.Name, dia, wt)
	return m
}

// near lists catalogue entries and existing filaments of the same vendor and
// material whose name has every colour word, for the review message.
func (x *index) near(vkey, mat, color string, dia, wt float64) []string {
	var out []string
	for i := range x.env.Filaments {
		f := &x.env.Filaments[i]
		if f.Vendor != nil && VendorKey(f.Vendor.Name) == vkey && Material(plan.Str(f.Material)) == mat && hasWords(plan.Str(f.Name), color) {
			out = append(out, describeFilament(f))
		}
	}
	var ext []string
	for _, e := range x.catalog[vkey+"|"+mat] {
		if near(e.Diameter, dia) && near(e.Weight, wt) && hasWords(e.Name, color) {
			ext = append(ext, fmt.Sprintf("external_id %s (%s)", e.ID, e.Name))
		}
	}
	sort.Strings(ext)
	return append(out, ext...)
}

func (x *index) vendorDisplay(vkey, brand string, ext *spoolman.ExternalFilament) string {
	if v, ok := x.vendors[vkey]; ok {
		return v.Name
	}
	if ext != nil {
		return ext.Manufacturer
	}
	for _, es := range x.catalog {
		if len(es) > 0 && VendorKey(es[0].Manufacturer) == vkey {
			return es[0].Manufacturer
		}
	}
	return strings.TrimSpace(brand)
}

func describeFilament(f *spoolman.Filament) string {
	s := fmt.Sprintf("filament_id %d (%s %s", f.ID, vendorName(f), plan.Str(f.Name))
	if f.ColorHex != nil {
		s += " #" + *f.ColorHex
	}
	return s + ")"
}

func vendorName(f *spoolman.Filament) string {
	if f.Vendor == nil {
		return ""
	}
	return f.Vendor.Name
}

// titleName builds a display name for a new filament: "Silk Gold".
func titleName(line, color string) string {
	return strings.TrimSpace(strings.TrimSpace(line) + " " + strings.TrimSpace(color))
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }
