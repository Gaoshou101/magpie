package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// `magpie provider set <id> gemini-model=path|body` sets whether a relay's
// Gemini API is asked for the model in the body as well as the path
// (#10401); a value it doesn't know is refused, never saved.
func TestApplyGeminiModel(t *testing.T) {
	p := provider.Provider{ID: "my-relay"}
	if err := applyPairs(&p, []string{"gemini-model=path"}); err != nil || !p.GeminiModelPathOnly {
		t.Fatalf("gemini-model=path: %v, pathOnly %v", err, p.GeminiModelPathOnly)
	}
	if err := applyPairs(&p, []string{"gemini-model=body"}); err != nil || p.GeminiModelPathOnly {
		t.Fatalf("gemini-model=body: %v, pathOnly %v", err, p.GeminiModelPathOnly)
	}
	p.GeminiModelPathOnly = true
	if err := applyPairs(&p, []string{"gemini-model=maybe"}); err == nil || !strings.Contains(err.Error(), "gemini-model=path|body") || !p.GeminiModelPathOnly {
		t.Fatalf("gemini-model=maybe: %v, pathOnly %v", err, p.GeminiModelPathOnly)
	}
}
