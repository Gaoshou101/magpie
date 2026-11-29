package plugin

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// #8143: plugins that store an account's identity under metadata.account
// (e.g., writing {type: "api", key: "oauth-...", metadata: {account: "..."}})
// must surface that identity in accountsOf, AuthWho, and host.js whoOf,
// while ignoring non-string metadata.account values without failing decode.
func TestMetadataAccountReadAsIdentity(t *testing.T) {
	stored := map[string]storedAuth{}
	rawJSON := []byte(`{
		"aws-quick": {
			"type": "api",
			"key": "oauth-example000000a12d",
			"metadata": {"account": "alice@example.com"}
		},
		"aws-quick#2": {
			"type": "api",
			"key": "oauth-example0000009b4c",
			"accountId": "acct-from-id",
			"metadata": {"account": {"nested": 123}}
		}
	}`)
	if err := json.Unmarshal(rawJSON, &stored); err != nil {
		t.Fatal(err)
	}
	goAccts := accountsOf(stored, "aws-quick")
	if len(goAccts) != 2 {
		t.Fatalf("accountsOf = %+v, want 2", goAccts)
	}
	if goAccts[0].AccountID != "alice@example.com" || goAccts[0].Hint != "a12d" {
		t.Fatalf("accountsOf[0] = %+v, want AccountID=alice@example.com Hint=a12d", goAccts[0])
	}
	if goAccts[1].AccountID != "acct-from-id" || goAccts[1].Hint != "9b4c" {
		t.Fatalf("accountsOf[1] = %+v, want AccountID=acct-from-id Hint=9b4c", goAccts[1])
	}

	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"metadata.account", `{"type":"api","key":"oauth-example000000a12d","metadata":{"account":"alice@example.com"}}`, "alice@example.com"},
		{"accountId wins", `{"type":"api","key":"k-123456789012","accountId":"acct-1","email":"e@x","metadata":{"email":"me@x","account":"ma@x"}}`, "acct-1"},
		{"metadata.email beats metadata.account", `{"type":"api","key":"k-123456789012","email":"e@x","metadata":{"email":"me@x","account":"ma@x"}}`, "me@x"},
		{"metadata.account beats email", `{"type":"api","key":"k-123456789012","email":"e@x","metadata":{"account":"ma@x"}}`, "ma@x"},
		{"object metadata.account ignored safely", `{"type":"api","key":"k-123456789012","accountId":"acct-2","metadata":{"account":{"id":1}}}`, "acct-2"},
		{"numeric metadata.account falls back to email", `{"type":"api","key":"k-123456789012","email":"e@x","metadata":{"account":42}}`, "e@x"},
		{"bool metadata.account alone returns empty", `{"type":"api","key":"k-123456789012","metadata":{"account":true}}`, ""},
	} {
		if got := AuthWho(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("%s: AuthWho = %q, want %q", tc.name, got, tc.want)
		}
	}

	t.Run("host.js", func(t *testing.T) {
		sandbox(t)
		t.Setenv("FAKE_BASE", "http://127.0.0.1:1/v1")
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		abs, _ := filepath.Abs("testdata/fake/index.js")
		if _, err := Add(ctx, abs); err != nil {
			t.Fatal(err)
		}
		if _, err := Import(ctx, "fakeco", map[string]any{
			"type":     "api",
			"key":      "oauth-example000000a12d",
			"metadata": map[string]any{"account": "alice@example.com"},
		}); err != nil {
			t.Fatal(err)
		}
		ps, err := Providers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var accts []Account
		for _, p := range ps {
			if p.ID == "fakeco" {
				accts = p.Accounts
			}
		}
		if len(accts) != 1 || accts[0].AccountID != "alice@example.com" || accts[0].Hint != "a12d" {
			t.Fatalf("host Providers accounts = %+v, want AccountID=alice@example.com Hint=a12d", accts)
		}
	})
}
