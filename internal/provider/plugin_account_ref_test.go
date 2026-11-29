package provider

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// #8143: plugin accounts (especially type="api" accounts without an
// accountId/email whose label is "API key …a12d") must resolve by their
// stable AccountIDs() id, unique 4-char key suffix (with or without leading
// ellipsis or legacy "API key " prefix), accountId/metadata.account identity,
// and usage().user, while refusing ambiguous suffixes, bare provider IDs,
// and raw secret keys.
func TestPluginAPIKeyAccountRefs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("DSH_HOME", "")
	t.Setenv("MAGPIE_BUN", "")
	t.Cleanup(func() { plugin.UseCached(nil); ForgetAccounts() })

	dir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugins.json"), []byte(`{"plugins":[{"spec":"magpie-aws-quick"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	authJSON := `{
  "aws-quick":   {"type":"api","key":"oauth-example000000a12d"},
  "aws-quick#2": {"type":"api","key":"oauth-example0000009b4c"}
}`
	if err := os.WriteFile(filepath.Join(dir, "plugin-auth.json"), []byte(authJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	plugin.UseCached([]plugin.Provider{{
		ID:   "aws-quick",
		Spec: "magpie-aws-quick",
		Name: "AWS Quick",
		Accounts: []plugin.Account{
			{Key: "aws-quick", Type: "api", Hint: "a12d"},
			{Key: "aws-quick#2", Type: "api", Hint: "9b4c"},
		},
		Models: []plugin.Model{{ID: "claude-sonnet-4-5", NPM: "@ai-sdk/anthropic"}},
	}})
	ForgetAccounts()

	p, err := Find("aws-quick")
	if err != nil {
		t.Fatal(err)
	}
	ids := p.AccountIDs()
	if len(ids) != 2 {
		t.Fatalf("AccountIDs = %+v, want 2", ids)
	}
	firstRef := "API key …a12d"
	firstID := ""
	for _, a := range ids {
		if a.User == firstRef {
			firstID = a.ID
		}
	}
	if firstID == "" {
		t.Fatalf("missing %q in %+v", firstRef, ids)
	}

	for _, ref := range []string{firstID, "a12d", "A12D", "…a12d", "...a12d", "API key …a12d", "API key ...a12d"} {
		got, ok := p.AccountRefOf(ref)
		if !ok || got != firstRef {
			t.Errorf("AccountRefOf(%q) = (%q, %v), want (%q, true)", ref, got, ok, firstRef)
		}
		if res, err := ResolveAccount("aws-quick", ref); err != nil || res != "aws-quick/"+firstID {
			t.Errorf("ResolveAccount(%q) = (%q, %v), want (%q, nil)", ref, res, err, "aws-quick/"+firstID)
		}
	}

	if err := SetAccountConcurrency("aws-quick", "a12d", new(2)); err != nil {
		t.Fatalf("SetAccountConcurrency by suffix: %v", err)
	}
	p2, _ := Find("aws-quick")
	if got, ok := p2.AccountConcurrencyOf(firstRef); !ok || got != 2 {
		t.Fatalf("AccountConcurrencyOf = (%d, %v), want (2, true)", got, ok)
	}

	for _, bad := range []string{"", "…", "...", "aws-quick", "0000", "API key a12d", "oauth-example000000a12d"} {
		if got, ok := p.AccountRefOf(bad); ok {
			t.Errorf("AccountRefOf(%q) unexpectedly matched %q", bad, got)
		}
	}

	loginUsageCache.Lock()
	if loginUsageCache.m == nil {
		loginUsageCache.m = map[string]loginUsageEntry{}
	}
	loginUsageCache.m["plugin:aws-quick/"+accountKey("API key …9b4c")] = loginUsageEntry{
		at: time.Now(),
		q:  SubscriptionQuota{Provider: "aws-quick", User: "138****0000"},
	}
	loginUsageCache.Unlock()
	t.Cleanup(func() {
		loginUsageCache.Lock()
		delete(loginUsageCache.m, "plugin:aws-quick/"+accountKey("API key …9b4c"))
		loginUsageCache.Unlock()
	})
	if got, ok := p.AccountRefOf("138****0000"); !ok || got != "API key …9b4c" {
		t.Errorf("AccountRefOf(PluginUser) = (%q, %v), want (%q, true)", got, ok, "API key …9b4c")
	}

	// Two accounts sharing the same 4-char hint (both with distinct named identities)
	// must refuse ambiguous suffix and legacy "API key …<suffix>" refs alike.
	if err := os.WriteFile(filepath.Join(dir, "plugin-auth.json"), []byte(`{
  "aws-quick":   {"type":"api","key":"oauth-111111111111a12d","metadata":{"account":"alice@example.com"}},
  "aws-quick#2": {"type":"api","key":"oauth-222222222222a12d","metadata":{"account":"bob@example.com"}}
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{
		ID:   "aws-quick",
		Spec: "magpie-aws-quick",
		Name: "AWS Quick",
		Accounts: []plugin.Account{
			{Key: "aws-quick", Type: "api", AccountID: "alice@example.com", Hint: "a12d"},
			{Key: "aws-quick#2", Type: "api", AccountID: "bob@example.com", Hint: "a12d"},
		},
		Models: []plugin.Model{{ID: "claude-sonnet-4-5", NPM: "@ai-sdk/anthropic"}},
	}})
	ForgetAccounts()
	pDup, err := Find("aws-quick")
	if err != nil {
		t.Fatal(err)
	}
	for _, ambig := range []string{"a12d", "…a12d", "...a12d", "API key …a12d", "API key ...a12d"} {
		if got, ok := pDup.AccountRefOf(ambig); ok {
			t.Fatalf("ambiguous %q resolved to %q, want false", ambig, got)
		}
	}
	dupIDs := pDup.AccountIDs()
	if got, ok := pDup.AccountRefOf(dupIDs[1].ID); !ok || got != dupIDs[1].User {
		t.Fatalf("stable ID on dup hint = (%q, %v), want (%q, true)", got, ok, dupIDs[1].User)
	}
}

// #8143: when an account previously keyed as "API key …a12d" gains a
// metadata.account identity after upgrade:
//  1. Legacy "API key …a12d" / "API key ...a12d" input refs still resolve to it.
//  2. If providers.json is transiently unreadable during the first load,
//     logins.json keeps the old label and retries migration on the next load.
//  3. Once providers.json is readable again, all saved per-account settings
//     (concurrency, cap, models, weight) move to the new identity.
func TestPluginAccountSettingsSurviveMetadataAccountUpgrade(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("DSH_HOME", "")
	t.Setenv("MAGPIE_BUN", "")
	t.Cleanup(func() { plugin.UseCached(nil); ForgetAccounts() })

	dir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugins.json"), []byte(`{"plugins":[{"spec":"magpie-aws-quick"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin-auth.json"), []byte(`{
  "aws-quick": {"type":"api","key":"oauth-example000000a12d"}
}`), 0o600); err != nil {
		t.Fatal(err)
	}

	plugin.UseCached([]plugin.Provider{{
		ID:       "aws-quick",
		Spec:     "magpie-aws-quick",
		Name:     "AWS Quick",
		Accounts: []plugin.Account{{Key: "aws-quick", Type: "api", Hint: "a12d"}},
		Models:   []plugin.Model{{ID: "claude-sonnet-4-5", NPM: "@ai-sdk/anthropic"}},
	}})
	ForgetAccounts()

	if err := SetAccountConcurrency("aws-quick", "API key …a12d", new(2)); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCap("aws-quick", "API key …a12d", 70); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountModels("aws-quick", "API key …a12d", []string{"claude-sonnet-4-5"}); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountWeight("aws-quick", "API key …a12d", 4); err != nil {
		t.Fatal(err)
	}

	// Simulate transient unreadable providers.json on first load after upgrade.
	savedProviders, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(Path() + ".bak")
	if err := os.WriteFile(Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "plugin-auth.json"), []byte(`{
  "aws-quick": {"type":"api","key":"oauth-example000000a12d","metadata":{"account":"alice@example.com"}}
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{
		ID:       "aws-quick",
		Spec:     "magpie-aws-quick",
		Name:     "AWS Quick",
		Accounts: []plugin.Account{{Key: "aws-quick", Type: "api", AccountID: "alice@example.com", Hint: "a12d"}},
		Models:   []plugin.Model{{ID: "claude-sonnet-4-5", NPM: "@ai-sdk/anthropic"}},
	}})
	ForgetAccounts()

	// Migration failed on corrupt providers.json -> logins.json must keep old label.
	pErr, err := Find("aws-quick")
	if err != nil {
		t.Fatal(err)
	}
	if refs := pErr.AccountRefs(); len(refs) != 1 || refs[0] != "API key …a12d" {
		t.Fatalf("after failed migration AccountRefs = %v, want [API key …a12d] so next load retries", refs)
	}

	// Restore providers.json and reload: migration must retry and succeed.
	if err := os.WriteFile(Path(), savedProviders, 0o600); err != nil {
		t.Fatal(err)
	}
	ForgetAccounts()
	p, err := Find("aws-quick")
	if err != nil {
		t.Fatal(err)
	}
	if refs := p.AccountRefs(); len(refs) != 1 || refs[0] != "alice@example.com" {
		t.Fatalf("after retry AccountRefs = %v, want [alice@example.com]", refs)
	}
	if got, ok := p.AccountConcurrencyOf("alice@example.com"); !ok || got != 2 {
		t.Errorf("AccountConcurrencyOf = (%d, %v), want (2, true)", got, ok)
	}
	if got := AccountCapOf("aws-quick", "alice@example.com"); got != 70 {
		t.Errorf("AccountCapOf = %d, want 70", got)
	}
	if _, ms, err := AccountModelsOf("aws-quick", "alice@example.com"); err != nil || len(ms) != 1 || ms[0] != "claude-sonnet-4-5" {
		t.Errorf("AccountModelsOf = (%v, %v), want ([claude-sonnet-4-5], nil)", ms, err)
	}
	if got := p.AccountWeight("alice@example.com"); got != 4 {
		t.Errorf("AccountWeight = %d, want 4", got)
	}

	for _, legacy := range []string{"API key …a12d", "API key ...a12d", "a12d"} {
		if got, ok := p.AccountRefOf(legacy); !ok || got != "alice@example.com" {
			t.Errorf("AccountRefOf(%q) after upgrade = (%q, %v), want (alice@example.com, true)", legacy, got, ok)
		}
	}
}
