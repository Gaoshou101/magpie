package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A provider's gemini-model=path, set with `magpie provider set <id>
// gemini-model=path` (#10401), is not in the editor: the editor's save
// keeps it.
func TestProviderSaveKeepsGeminiModelPathOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "hub", Name: "AIHUB", Gemini: "https://example.invalid/v1beta", Key: "k", GeminiModelPathOnly: true}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(`{"id":"hub","name":"AIHUB","gemini":"https://example.invalid/v1beta"}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got, err := provider.Find("hub")
	if err != nil {
		t.Fatal(err)
	}
	if !got.GeminiModelPathOnly {
		t.Fatal("gemini-model=path was dropped by the editor's save")
	}
}
