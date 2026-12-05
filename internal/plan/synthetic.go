package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// SyntheticOrderID builds the id used with --no-order:
// manual-<date>-<first 8 hex of sha256 over the normalised items>.
// The same paste on the same day gives the same id, so it is still deduplicated.
func SyntheticOrderID(o Order) string {
	h := sha256.New()
	for _, it := range o.Items {
		fmt.Fprintf(h, "%s|%s|%s|%s|", low(it.Brand), low(it.Material), low(it.ProductLine), strings.ToLower(strings.TrimSpace(it.Title)))
		for _, c := range it.Colors {
			fmt.Fprintf(h, "%s,", strings.ToLower(strings.TrimSpace(c.Name)))
		}
		if it.Quantity != nil {
			fmt.Fprintf(h, "q%d", *it.Quantity)
		}
		if it.SpoolsPerPack != nil {
			fmt.Fprintf(h, "p%d", *it.SpoolsPerPack)
		}
		h.Write([]byte{'\n'})
	}
	return fmt.Sprintf("manual-%s-%s", Str(o.OrderDate), hex.EncodeToString(h.Sum(nil))[:8])
}

func low(s *string) string { return strings.ToLower(strings.TrimSpace(Str(s))) }
