package resolve

import (
	"strings"
	"unicode"
)

// vendorAliases maps a vendor key (see VendorKey) to the key it should be
// compared as. Most brands need no entry: "SUNLU" and "Sunlu" share a key.
var vendorAliases = map[string]string{
	"bambu":     "bambulab",
	"bambulabs": "bambulab",
	"esun3d":    "esun",
	"elegoo3d":  "elegoo",
}

// VendorKey reduces a brand or vendor name to lowercase letters and digits,
// then applies vendorAliases.
func VendorKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	k := b.String()
	if a, ok := vendorAliases[k]; ok {
		return a
	}
	return k
}

// materialAliases maps a compact upper-case material to its canonical form.
var materialAliases = map[string]string{
	"PLAPLUS":   "PLA+",
	"PLA-PLUS":  "PLA+",
	"PLAPRO":    "PLA+",
	"PLA-PRO":   "PLA+",
	"PET-G":     "PETG",
	"PLA-PLUS+": "PLA+",
}

// Material returns the canonical material name: upper case, spaces as "-",
// plus the alias table (PLA Plus → PLA+, PET-G → PETG).
func Material(s string) string {
	m := strings.ToUpper(strings.Join(strings.Fields(s), "-"))
	if a, ok := materialAliases[m]; ok {
		return a
	}
	if a, ok := materialAliases[strings.ReplaceAll(m, "-", "")]; ok {
		return a
	}
	return m
}

// splitMaterialVersion moves a trailing version from a material into the
// product line: "PLA+2.0" → ("PLA+", "2.0"). Catalogue names carry the
// version ("2.0 Black"), not the material.
func splitMaterialVersion(material string) (string, string) {
	for _, v := range []string{"2.0", "3.0"} {
		if strings.HasSuffix(material, v) && len(material) > len(v) {
			return strings.TrimRight(strings.TrimSuffix(material, v), " -"), v
		}
	}
	return material, ""
}

// productLineAliases maps vendor key → lower-case product line → the prefix
// the catalogue uses. Bambu Lab's "Basic" line has no prefix in SpoolmanDB.
var productLineAliases = map[string]map[string]string{
	"bambulab": {"basic": "", "pla basic": ""},
}

// ProductLine returns the catalogue name prefix for a product line.
func ProductLine(vendorKey, line string) string {
	l := NameKey(line)
	if m, ok := productLineAliases[vendorKey]; ok {
		if a, ok := m[l]; ok {
			return a
		}
	}
	return l
}

// NameKey normalises a filament or colour name for equality checks:
// lower case, anything other than letters, digits, "+" and "." becomes a
// space, and spaces collapse. "High Speed Matte - Green" → "high speed matte green".
func NameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// ExpectedName is the catalogue-style name for a colour in a product line.
func ExpectedName(vendorKey, productLine, color string) string {
	line := ProductLine(vendorKey, productLine)
	c := NameKey(color)
	if line == "" || strings.HasPrefix(c+" ", line+" ") {
		return c
	}
	return line + " " + c
}

// hasWords reports whether every word of want appears in name.
func hasWords(name, want string) bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(NameKey(name)) {
		words[w] = true
	}
	for _, w := range strings.Fields(NameKey(want)) {
		if !words[w] {
			return false
		}
	}
	return true
}

// normHex upper-cases a hex colour and drops a leading "#".
func normHex(s string) string { return strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s), "#")) }

// densities are used for filaments created without a catalogue entry.
var densities = map[string]float64{
	"PLA": 1.24, "PLA+": 1.24, "PETG": 1.27, "ABS": 1.04, "ASA": 1.07,
	"TPU": 1.21, "PC": 1.20, "PLA-CF": 1.29, "PETG-CF": 1.30, "PCTG": 1.23,
}

// Density returns a typical density for a material (PLA's when unknown).
func Density(material string) float64 {
	if d, ok := densities[material]; ok {
		return d
	}
	return 1.24
}
