package gateway

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #10702: gemini-helium names no generation digit, so it went out with a
// thinkingBudget the Google platform turns away with a 400; its levels are
// Gemini 4's own (minimal, low, medium, high, xhigh), and models.dev lists
// them, so it is asked a level from the first request, the effort the
// client chose, and models whose levels aren't known keep their budget.
func TestGeminiNoGenerationDigitLevelFromCatalog(t *testing.T) {
	fresh(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"google":{"models":{
	"gemini-helium":{"id":"gemini-helium","reasoning_options":[{"type":"effort","values":["minimal","low","medium","high","xhigh"]}]}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	var mu sync.Mutex
	asked := map[string]map[string]any{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		model := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1beta/models/"), ":streamGenerateContent")
		gen, _ := body["generationConfig"].(map[string]any)
		tc, _ := gen["thinkingConfig"].(map[string]any)
		mu.Lock()
		asked[model] = tc
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, vertexPong)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "gh", Name: "Google", Key: "k", Catalog: "google",
		Gemini: up.URL + "/v1beta", Models: []string{"gemini-helium"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	level := func(l string) map[string]any { return map[string]any{"thinkingLevel": l, "includeThoughts": true} }
	for _, c := range []struct {
		model, effort string
		want          map[string]any
	}{
		{"gemini-helium", "low", level("low")},
		{"gemini-helium", "medium", level("medium")},
		{"gemini-helium", "high", level("high")},
		{"gemini-helium", "xhigh", level("xhigh")},
	} {
		body := `{"model":"gh/` + c.model + `","stream":true,"reasoning_effort":"` + c.effort + `","messages":[{"role":"user","content":"hi"}]}`
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Errorf("%s at %s: status %d: %s", c.model, c.effort, rec.Code, rec.Body.String())
			continue
		}
		mu.Lock()
		got := asked[c.model]
		mu.Unlock()
		if !maps.Equal(got, c.want) {
			t.Errorf("%s at %s: thinkingConfig %v, want %v", c.model, c.effort, got, c.want)
		}
	}
}
