package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #11184 (chengbot-ai): /v1/rerank for a Qwen (China) rerank model
// (qwen-cn/qwen3.7-text-rerank) went to the chat base's /rerank
// (dashscope.aliyuncs.com/compatible-mode/v1/rerank), which DashScope
// answers 404 with an empty body ("refused with no details — Qwen (China)
// may not serve this API"). Its rerank models are served on the rerank
// API, <root>/compatible-api/v1/reranks, the same key answering, in the
// shape Cohere, Jina and Voyage share. No real DashScope account was
// asked.
func TestDashScopeRerankAsksItsOwnAPI(t *testing.T) {
	fresh(t)
	var asked []string
	var sent []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := ""
		if r.URL.Path == "/compatible-mode/v1/models" || r.URL.Path == "/compatible-mode/v1/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"object":"list","data":[` +
				`{"id":"qwen3.7-max","object":"model"},` +
				`{"id":"qwen3.7-text-rerank","object":"model"}]}`))
			return
		}
		bb, _ := io.ReadAll(r.Body)
		asked = append(asked, r.Method+" "+r.URL.Path)
		sent = append(sent, r.Header.Get("Authorization")+" "+string(bb))
		if strings.HasSuffix(r.URL.Path, "/reranks") {
			body = `{"object":"list","results":[{"index":0,"relevance_score":0.44}]}`
		} else {
			// the chat base's /rerank, as DashScope answered it
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	defer up.Close()
	saveFetched(t, provider.Provider{ID: "qwcn", Name: "Qwen China", Preset: "qwen-cn",
		Chat: up.URL + "/compatible-mode/v1", Key: "k", Models: []string{"qwen3.7-max"}})
	s := New()

	if code, raw := postRetrieval(t, s, "/v1/rerank", `{"model":"qwcn/qwen3.7-text-rerank","query":"ping","documents":["pong"]}`); code != 200 || !strings.Contains(raw, `"relevance_score":0.44`) {
		t.Fatalf("rerank: %d %s (asked %v)", code, raw, asked)
	}
	if len(asked) != 1 || asked[0] != "POST /compatible-api/v1/reranks" {
		t.Fatalf("DashScope was asked %v, want POST /compatible-api/v1/reranks alone", asked)
	}
	// the key as the provider signs a chat call, the model id DashScope
	// takes, and the caller's other fields as sent
	if !strings.HasPrefix(sent[0], "Bearer k ") || !strings.Contains(sent[0], `"model":"qwen3.7-text-rerank"`) ||
		!strings.Contains(sent[0], `"query":"ping"`) || !strings.Contains(sent[0], `"documents":["pong"]`) {
		t.Fatalf("DashScope was sent %q", sent[0])
	}

	// the model id is DashScope's own; the other fields as the caller sent them
	if code, raw := postRetrieval(t, s, "/v1/rerank", `{"model":"qwen3.7-text-rerank","query":"q","documents":["a","b"],"top_n":1}`); code != 200 {
		t.Fatalf("bare id: %d %s", code, raw)
	} else if n := len(sent); n != 2 || !strings.Contains(sent[1], `"model":"qwen3.7-text-rerank"`) || !strings.Contains(sent[1], `"top_n":1`) {
		t.Fatalf("bare id was sent %q", sent[n-1])
	}

	// an embedding model stays on the compatible-mode base, which serves
	// /embeddings; a non-rerank model of the provider is no rerank call
	if !dashScopeRerank(provider.Provider{ID: "qwcn", Preset: "qwen-cn", Key: "k"}, "qwen3.7-text-rerank") {
		t.Fatal("the preset's rerank model isn't asked at DashScope's rerank API")
	}
	for _, p := range []provider.Provider{
		{ID: "x", Chat: "https://api.deepseek.com/v1", Key: "k"},
		{ID: "relay", Chat: "https://relay.example.com/v1", Key: "k"},
	} {
		if dashScopeRerank(p, "rerank-1") {
			t.Fatalf("%s is asked as DashScope", p.ID)
		}
	}
	if dashScopeRerank(provider.Provider{ID: "qwcn", Preset: "qwen-cn", Key: "k"}, "qwen3.7-max") {
		t.Fatal("a chat model is asked at the rerank API")
	}
}
