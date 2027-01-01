package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A /v1/responses request that names its effort at the top
// (reasoning_effort, a Chat Completions style field some clients send),
// to an upstream that serves Responses natively, went upstream as it came
// and was turned away there: the Responses API names it in reasoning, so
// the top-level field is an unknown argument to it (#12129).
func TestResponsesTopLevelEffortRelayedAsReasoning(t *testing.T) {
	fresh(t)
	var got []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `event: response.completed`+"\n"+`data: {"type":"response.completed","sequence_number":1,"response":{"id":"resp_1","object":"response","status":"completed","model":"m1","output":[{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"pong"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`+"\n")
	}))
	t.Cleanup(up.Close)
	saveVendor(t, provider.Provider{
		ID:        "native",
		Name:      "Native Responses",
		Responses: up.URL + "/v1",
		BaseAPI:   string(provider.Responses),
		Key:       "k",
		Models:    []string{"m1"},
	})
	h := New().Handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"native/m1","input":[{"role":"user","content":[{"type":"input_text","text":"Reply with exactly: pong"}]}],"store":false,"stream":false,"reasoning_effort":"low","max_output_tokens":64}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var top struct {
		ReasoningEffort string           `json:"reasoning_effort"`
		Reasoning       *json.RawMessage `json:"reasoning"`
	}
	if err := json.Unmarshal(got, &top); err != nil {
		t.Fatalf("upstream body: %v", err)
	}
	if top.ReasoningEffort != "" {
		t.Errorf("reasoning_effort went upstream, which the Responses API doesn't take (400 there): %q", top.ReasoningEffort)
	}
	if top.Reasoning == nil {
		t.Fatalf("no reasoning object upstream: %s", got)
	}
	var r struct {
		Effort string `json:"effort"`
	}
	if err := json.Unmarshal(*top.Reasoning, &r); err != nil || r.Effort != "low" {
		t.Errorf("reasoning.effort = %q (%v), want \"low\"", r.Effort, err)
	}
}

// A request that already names its effort in reasoning keeps that one:
// the top-level field doesn't win, and reasoning's other members (the
// summary a Codex client asks) stay as they were.
func TestResponsesTopLevelEffortKeepsReasoningObject(t *testing.T) {
	var body = []byte(`{"model":"m","input":"hi","reasoning":{"effort":"high","summary":"auto"},"reasoning_effort":"low"}`)
	out := effortAsReasoning(provider.Responses, body)
	var top struct {
		ReasoningEffort string `json:"reasoning_effort"`
		Reasoning       struct {
			Effort  string `json:"effort"`
			Summary string `json:"summary"`
		} `json:"reasoning"`
	}
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatalf("out: %v", err)
	}
	if top.ReasoningEffort != "" {
		t.Errorf("reasoning_effort stayed: %q", top.ReasoningEffort)
	}
	if top.Reasoning.Effort != "high" || top.Reasoning.Summary != "auto" {
		t.Errorf("reasoning = %+v, want effort high summary auto", top.Reasoning)
	}
}

// A Chat request keeps its reasoning_effort: that is where Chat reads it.
// A Responses request with no such field goes as it came, byte for byte.
func TestResponsesTopLevelEffortLeavesOthersAsTheyWere(t *testing.T) {
	chat := []byte(`{"model":"m","messages":[],"reasoning_effort":"low"}`)
	if !bytesEqual(effortAsReasoning(provider.Chat, chat), chat) {
		t.Errorf("a Chat request was changed")
	}
	responses := []byte(`{"model":"m","input":"hi","stream":true}`)
	if !bytesEqual(effortAsReasoning(provider.Responses, responses), responses) {
		t.Errorf("a Responses request with no effort was changed")
	}
}

func bytesEqual(a, b []byte) bool { return string(a) == string(b) }

// A top-level effort of nothing said (empty) is no ask: the field goes
// alone, and nothing else changes — a native Responses upstream would
// turn the empty field away as an unknown argument like any other. With
// reasoning beside it the body goes as it came.
func TestResponsesTopLevelEffortBlankGoes(t *testing.T) {
	blank := []byte(`{"model":"m","input":"hi","reasoning_effort":""}`)
	out := effortAsReasoning(provider.Responses, blank)
	if bytesEqual(out, blank) {
		t.Errorf("the empty field stayed: %s", out)
	}
	var top struct {
		ReasoningEffort string           `json:"reasoning_effort"`
		Model           string           `json:"model"`
		Input           string           `json:"input"`
		Reasoning       *json.RawMessage `json:"reasoning"`
	}
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatalf("out: %v", err)
	}
	if top.ReasoningEffort != "" || top.Model != "m" || top.Input != "hi" || top.Reasoning != nil {
		t.Errorf("out = %s, want the field alone gone", out)
	}
	spaced := []byte(`{"model":"m","input":"hi","reasoning":{"summary":"auto"},"reasoning_effort":"  "}`)
	if !bytesEqual(effortAsReasoning(provider.Responses, spaced), spaced) {
		t.Errorf("a blank effort beside reasoning was changed")
	}
}
