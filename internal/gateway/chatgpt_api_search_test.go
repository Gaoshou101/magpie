package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// ChatGPT API (Sign in with ChatGPT) accounts speak the Responses API and
// run web_search themselves, like Codex accounts do: a client's web_search
// tool must reach /v1/responses instead of being silently dropped (#11996).
func TestChatGPTAPISearchesItself(t *testing.T) {
	p := provider.Provider{
		ID:      provider.ChatGPTAPIID,
		Account: &provider.Account{Agent: provider.ChatGPTAPIID, User: "u@example.com"},
	}
	if !searchesItself(p, provider.Responses) {
		t.Fatal("searchesItself(chatgpt-api account, Responses) = false, want true")
	}
	if searchesItself(p, provider.Anthropic) {
		t.Fatal("searchesItself(chatgpt-api account, Anthropic) = true, want false")
	}
}

// A ChatGPT API account searches for its own models only: ranking it as a
// searcher for other models would spend its quota, which nobody asked for.
func TestChatGPTAPISearchRank(t *testing.T) {
	p := provider.Provider{
		ID:      provider.ChatGPTAPIID,
		Account: &provider.Account{Agent: provider.ChatGPTAPIID, User: "u@example.com"},
	}
	if r := searchRank(p); r != -1 {
		t.Fatalf("searchRank(chatgpt-api account) = %d, want -1", r)
	}
}
