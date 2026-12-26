package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #8665: a client's reasoning_effort "off" reaches Command Code as its own
// off spelling, "off", not the model's least level: Command Code has no
// toggle in its body and turns "none" away (400), so "none" fitted to its
// levels went out as low and the model went on thinking.
func TestCommandCodeOffEffortAsOff(t *testing.T) {
	var mu sync.Mutex
	var sent []any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q map[string]any
		json.Unmarshal(b, &q)
		mu.Lock()
		sent = append(sent, q["reasoning_effort"])
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"c1","model":"m1","choices":[{"delta":{"role":"assistant","content":"ok"},"finish_reason":null}]}`,
			`data: {"id":"c1","choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`data: [DONE]`))
	}))
	t.Cleanup(up.Close)
	fresh(t)
	if err := provider.Save(provider.Provider{
		ID: "cc", Name: "Command Code", Preset: "commandcode", Key: "k",
		Chat: up.URL + "/provider/v1", Models: []string{"deepseek-v4.1-flash"},
	}); err != nil {
		t.Fatal(err)
	}
	post(t, "/v1/chat/completions",
		`{"model":"cc/deepseek-v4.1-flash","reasoning_effort":"off","messages":[{"role":"user","content":"hi"}]}`)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("asked %d times, want 1: %v", len(sent), sent)
	}
	if sent[0] != "off" {
		t.Errorf("reasoning_effort sent %v, want \"off\" (Command Code's own off word)", sent[0])
	}
}
