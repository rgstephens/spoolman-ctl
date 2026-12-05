package extract

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAPI answers /v1/messages with the given plans in turn.
func fakeAPI(t *testing.T, plans ...string) (*httptest.Server, *int32) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := atomic.AddInt32(&n, 1) - 1
		p := plans[min(int(i), len(plans)-1)]
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": DefaultModel,
			"content":     []any{map[string]any{"type": "text", "text": p}},
			"stop_reason": "end_turn",
			"usage":       map[string]any{"input_tokens": 100, "output_tokens": 10},
		})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", "test")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	return srv, &n
}

const (
	emptyPlan = `{"version":1,"orders":[]}`
	onePlan   = `{"version":1,"orders":[{"source":"other","order_number":null,"order_date":null,"currency":null,"ignored_items":[],"items":[{"title":"PLA","asin":null,"sku":null,"brand":"SUNLU","material":"PLA","product_line":null,"diameter_mm":null,"net_weight_g":null,"spools_per_pack":null,"quantity":null,"line_total":null,"colors":[{"name":"Black","hex":null,"code":null}]}]}]}`
)

func TestRetryOnEmptyPlan(t *testing.T) {
	_, n := fakeAPI(t, emptyPlan, emptyPlan, onePlan)
	p, u, err := Extract(context.Background(), "SUNLU PLA Black", "", time.Second*5)
	if err != nil {
		t.Fatal(err)
	}
	if *n != 3 || len(p.Orders) != 1 || u.InputTokens != 300 {
		t.Fatalf("calls %d, orders %d, input tokens %d; want 3, 1, 300", *n, len(p.Orders), u.InputTokens)
	}
}

func TestGiveUpAfterMaxAttempts(t *testing.T) {
	_, n := fakeAPI(t, emptyPlan)
	p, _, err := Extract(context.Background(), "hello", "", time.Second*5)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Orders) != 0 || *n != maxAttempts {
		t.Fatalf("err %v, orders %d, calls %d", err, len(p.Orders), *n)
	}
}

func TestNoRetryWhenItemsFound(t *testing.T) {
	_, n := fakeAPI(t, onePlan)
	if _, _, err := Extract(context.Background(), "SUNLU PLA Black", "", time.Second*5); err != nil || *n != 1 {
		t.Fatalf("err %v, calls %d", err, *n)
	}
}
