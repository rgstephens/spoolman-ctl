// Package extract asks Claude to read order text and return a plan.
package extract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/rgstephens/spoolman-ctl/internal/plan"
)

// DefaultModel is used when --model and SPOOLCTL_MODEL are unset.
const DefaultModel = "claude-haiku-5-5"

// maxInput keeps a stray huge paste from turning into a large bill.
const maxInput = 200_000

const system = `You extract 3D printer filament purchases from text a user pasted: an order page, an order email, a shop product page, or product titles. Return the plan JSON described by the schema.

Rules:
- Copy, don't guess. A field the text doesn't state is null. Never invent hex colours, prices, order numbers or dates.
- The user pastes text about filament they bought. A product page, cart, or bare product titles with no order details still describe a purchase: return one order with order_number null holding those products. Return no orders only if the text describes no filament at all.
- One order per order number. Text with no order number is one order with order_number null.
- items are only filament the customer bought on this order. Skip recommendations, "items from your list", "customers also bought", ads, and browsing history. Purchased items that are not filament go in ignored_items by title.
- title is the product title as written (once, even if the page repeats it).
- brand is the filament maker (SUNLU, Bambu Lab, eSUN, Polymaker...), not the seller. A Bambu Lab store page with "Bambu Credits" or Bambu product names is brand "Bambu Lab", source "bambu".
- material is the base material only (PLA, PLA+, PETG, ABS, ASA, TPU, PLA-CF...). "PLA Plus" is PLA+. Finish and line words (Silk, Matte, Basic, High Speed, 2.0) go in product_line, never in material. "PLA+2.0" is material PLA+ with product_line 2.0.
- net_weight_g is the net weight of one spool: "4-Pack (4KG)" is 4 spools of 1000 g.
- spools_per_pack counts spools in one pack as sold; quantity is how many packs were bought (null if not stated).
- colors is never empty: one entry when every spool is the same colour, otherwise exactly one entry per spool in the pack, in the order listed. A multi-colour pack's colours are often listed far below the title (e.g. "What colors are in the pack"); find them. If the text names no colour at all, give one entry with name "". name is the vendor's colour name without the product line ("Gold", not "Silk Gold"). code is a vendor colour code if given, e.g. "Jade White (10100)" gives name "Jade White", code "10100".
- line_total is what was paid for the line (all packs) after item discounts, before tax and shipping. On a product page, use the current price, not the typical or list price.
- order_date as YYYY-MM-DD. currency as an ISO code.`

// Usage reports tokens for one extraction.
type Usage struct {
	Model        string `json:"model"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
}

// Extract sends text to the model and parses the plan it returns.
func Extract(ctx context.Context, text, model string, timeout time.Duration) (*plan.Plan, Usage, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, Usage{}, errors.New("no order text")
	}
	if len(text) > maxInput {
		return nil, Usage{}, fmt.Errorf("order text is %d bytes; the limit is %d. Paste just the order", len(text), maxInput)
	}
	if model == "" {
		model = DefaultModel
	}
	client := anthropic.NewClient(option.WithRequestTimeout(timeout))
	// The model sometimes returns an empty plan for text that plainly lists
	// filament (about 1 call in 20 in testing). Ask again before giving up.
	var total Usage
	for attempt := 1; ; attempt++ {
		p, u, err := extractOnce(ctx, client, text, model)
		total.Model = u.Model
		total.InputTokens += u.InputTokens
		total.OutputTokens += u.OutputTokens
		if err != nil || hasItems(p) || attempt == maxAttempts {
			return p, total, err
		}
	}
}

const maxAttempts = 3

func hasItems(p *plan.Plan) bool {
	for _, o := range p.Orders {
		if len(o.Items) > 0 || len(o.IgnoredItems) > 0 {
			return true
		}
	}
	return false
}

func extractOnce(ctx context.Context, client anthropic.Client, text, model string) (*plan.Plan, Usage, error) {
	msg, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: 16000,
		System:    []anthropic.TextBlockParam{{Text: system}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("<order_text>\n" + text + "\n</order_text>")),
		},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortLow,
			Format: anthropic.JSONOutputFormatParam{Schema: plan.Schema()},
		},
	})
	if err != nil {
		return nil, Usage{}, fmt.Errorf("Claude API: %w", err)
	}
	u := Usage{Model: string(msg.Model), InputTokens: msg.Usage.InputTokens, OutputTokens: msg.Usage.OutputTokens}
	switch msg.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonMaxTokens:
		return nil, u, errors.New("Claude API: response cut off (max_tokens); paste fewer orders at once")
	default:
		return nil, u, fmt.Errorf("Claude API: stopped with %q", msg.StopReason)
	}
	var sb strings.Builder
	for _, b := range msg.Content {
		if t, ok := b.AsAny().(anthropic.TextBlock); ok {
			sb.WriteString(t.Text)
		}
	}
	var p plan.Plan
	if err := json.Unmarshal([]byte(sb.String()), &p); err != nil {
		return nil, u, fmt.Errorf("Claude API: response is not a plan: %w", err)
	}
	return &p, u, nil
}
