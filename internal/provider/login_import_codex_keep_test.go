package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A freshly obtained Codex auth.json (codex login --device-auth) carries a
// valid, unexpired access and id token. Importing it must keep those tokens
// as they came, like a Claude import does: an unconditional forced refresh
// mints a second token seconds after the first, which OpenAI reads as
// token misuse and answers with 401 invalidated oauth token (#11868).
func TestImportCodexKeepsFreshTokens(t *testing.T) {
	home := claudeHome(t)
	var mu sync.Mutex
	asked := map[string]int{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		asked[body["refresh_token"]]++
		mu.Unlock()
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
	}))
	defer fake.Close()
	old := codexTokenURL
	t.Cleanup(func() { codexTokenURL = old })
	codexTokenURL = fake.URL

	good := fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())})
	idTok := fakeJWT(map[string]any{"email": "fresh@example.com",
		"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-fresh"}})
	file := `{"OPENAI_API_KEY":null,"auth_mode":"chatgpt","tokens":{"id_token":"` + idTok +
		`","access_token":"` + good + `","refresh_token":"r-keep","account_id":"acct-fresh"}}`
	rs, err := ImportLogins(t.Context(), "codex", []string{file})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 {
		t.Fatalf("ImportLogins returned %d accounts, want 1", len(rs))
	}
	if a := rs[0]; a.Status == "" || a.Status == "failed" {
		t.Fatalf("import status = %q, error %q, want added", a.Status, a.Error)
	}

	mu.Lock()
	defer mu.Unlock()
	if n := asked["r-keep"]; n != 0 {
		t.Fatalf("import refreshed the imported tokens %d time(s), want no refresh at all", n)
	}
	var kept bool
	loginsMu.Lock()
	ls := readLogins()
	loginsMu.Unlock()
	var a codexAuth
	for _, l := range ls {
		if l.User == "fresh@example.com" {
			kept = true
			if json.Unmarshal(l.Auth, &a) != nil {
				t.Fatal("kept auth not codexAuth")
			}
		}
	}
	if !kept {
		t.Fatal("imported sign-in not kept")
	}
	if a.Tokens.AccessToken != good {
		t.Fatal("imported access token was replaced, want the fresh one kept as it came")
	}
	if a.Tokens.RefreshToken != "r-keep" {
		t.Fatalf("refresh token = %q, want r-keep as it came", a.Tokens.RefreshToken)
	}
	_ = home
}

// An import whose access token is missing or near its end still refreshes:
// the refresh path is the fallback, not the default.
func TestImportCodexStaleTokensStillRefresh(t *testing.T) {
	claudeHome(t)
	var mu sync.Mutex
	asked := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["refresh_token"] != "r-stale" {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
			return
		}
		mu.Lock()
		asked++
		mu.Unlock()
		who := "stale"
		json.NewEncoder(w).Encode(map[string]any{
			"id_token": fakeJWT(map[string]any{"email": who + "@example.com",
				"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-" + who}}),
			"access_token":  fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())}),
			"refresh_token": "n-" + who,
		})
	}))
	defer fake.Close()
	old := codexTokenURL
	t.Cleanup(func() { codexTokenURL = old })
	codexTokenURL = fake.URL

	// no access token at all: only a refresh token, as a bare line holds
	rs, err := ImportLogins(t.Context(), "codex", []string{`{"type":"codex","refresh_token":"r-stale"}`})
	if err != nil {
		t.Fatal(err)
	}
	if a := rs[0]; a.Status == "" || a.Status == "failed" {
		t.Fatalf("import status = %q, error %q, want added", a.Status, a.Error)
	}
	mu.Lock()
	defer mu.Unlock()
	if asked != 1 {
		t.Fatalf("tokenless import refreshed %d time(s), want 1", asked)
	}
}
