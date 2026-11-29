package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// #8143: plugin API-key accounts print a stable id in account-concurrency,
// account-models, account-cap and account-weight listings, and accept that
// id, the 4-char key suffix, or the identity from metadata.account as
// <account|key>.
func TestPluginAPIKeyCLIListsIDAndAcceptsRefs(t *testing.T) {
	t.Run("unlabeled api keys", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
		t.Setenv("DSH_HOME", "")
		t.Setenv("MAGPIE_BUN", "")
		t.Cleanup(func() { plugin.UseCached(nil); provider.ForgetAccounts() })

		dir := filepath.Join(home, ".config", "magpie")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugins.json"), []byte(`{"plugins":[{"spec":"magpie-aws-quick"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin-auth.json"), []byte(`{
  "aws-quick":   {"type":"api","key":"oauth-example000000a12d"},
  "aws-quick#2": {"type":"api","key":"oauth-example0000009b4c"}
}`), 0o600); err != nil {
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
		provider.ForgetAccounts()

		p, err := provider.Find("aws-quick")
		if err != nil {
			t.Fatal(err)
		}
		var id1, id2 string
		for _, a := range p.AccountIDs() {
			switch a.User {
			case "API key …a12d":
				id1 = a.ID
			case "API key …9b4c":
				id2 = a.ID
			}
		}
		if id1 == "" || id2 == "" {
			t.Fatalf("missing ids in %+v", p.AccountIDs())
		}

		for _, cmd := range []string{"account-concurrency", "account-models", "account-cap", "account-weight"} {
			out, err := said(t, func() error { return providerCmd([]string{"provider", cmd, "aws-quick"}) })
			if err != nil {
				t.Fatalf("%s list: %v", cmd, err)
			}
			if !strings.Contains(out, id1) || !strings.Contains(out, id2) {
				t.Errorf("%s list missing stable ids (%s, %s):\n%s", cmd, id1, id2, out)
			}
		}

		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-concurrency", "aws-quick", "a12d", "2"})
		}); err != nil {
			t.Fatalf("account-concurrency by suffix: %v", err)
		}
		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-concurrency", "aws-quick", id2, "3"})
		}); err != nil {
			t.Fatalf("account-concurrency by id: %v", err)
		}
		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-cap", "aws-quick", "…a12d", "70%"})
		}); err != nil {
			t.Fatalf("account-cap by ellipsis suffix: %v", err)
		}

		p2, _ := provider.Find("aws-quick")
		if got, ok := p2.AccountConcurrencyOf("API key …a12d"); !ok || got != 2 {
			t.Fatalf("first concurrency = (%d, %v), want (2, true)", got, ok)
		}
		if got, ok := p2.AccountConcurrencyOf("API key …9b4c"); !ok || got != 3 {
			t.Fatalf("second concurrency = (%d, %v), want (3, true)", got, ok)
		}
		if got := provider.AccountCapOf("aws-quick", "API key …a12d"); got != 70 {
			t.Fatalf("first cap = %d, want 70", got)
		}
	})

	t.Run("with metadata.account", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
		t.Setenv("DSH_HOME", "")
		t.Setenv("MAGPIE_BUN", "")
		t.Cleanup(func() { plugin.UseCached(nil); provider.ForgetAccounts() })

		dir := filepath.Join(home, ".config", "magpie")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugins.json"), []byte(`{"plugins":[{"spec":"magpie-aws-quick"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin-auth.json"), []byte(`{
  "aws-quick":   {"type":"api","key":"oauth-example000000a12d","metadata":{"account":"alice@example.com"}},
  "aws-quick#2": {"type":"api","key":"oauth-example0000009b4c","metadata":{"account":"bob@example.com"}}
}`), 0o600); err != nil {
			t.Fatal(err)
		}
		plugin.UseCached([]plugin.Provider{{
			ID:   "aws-quick",
			Spec: "magpie-aws-quick",
			Name: "AWS Quick",
			Accounts: []plugin.Account{
				{Key: "aws-quick", Type: "api", AccountID: "alice@example.com", Hint: "a12d"},
				{Key: "aws-quick#2", Type: "api", AccountID: "bob@example.com", Hint: "9b4c"},
			},
			Models: []plugin.Model{{ID: "claude-sonnet-4-5", NPM: "@ai-sdk/anthropic"}},
		}})
		provider.ForgetAccounts()

		p, err := provider.Find("aws-quick")
		if err != nil {
			t.Fatal(err)
		}
		var id1, id2 string
		for _, a := range p.AccountIDs() {
			switch a.User {
			case "alice@example.com":
				id1 = a.ID
			case "bob@example.com":
				id2 = a.ID
			}
		}
		if id1 == "" || id2 == "" {
			t.Fatalf("missing ids in %+v", p.AccountIDs())
		}

		out, err := said(t, func() error { return providerCmd([]string{"provider", "account-concurrency", "aws-quick"}) })
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if !strings.Contains(out, "alice@example.com") || !strings.Contains(out, id1) || !strings.Contains(out, id2) {
			t.Fatalf("list missing email or ids:\n%s", out)
		}

		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-concurrency", "aws-quick", "alice@example.com", "2"})
		}); err != nil {
			t.Fatalf("by email: %v", err)
		}
		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-concurrency", "aws-quick", id2, "4"})
		}); err != nil {
			t.Fatalf("by id: %v", err)
		}
		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-weight", "aws-quick", "a12d", "3"})
		}); err != nil {
			t.Fatalf("by suffix: %v", err)
		}
		if _, err := said(t, func() error {
			return providerCmd([]string{"provider", "account-cap", "aws-quick", "API key …a12d", "75%"})
		}); err != nil {
			t.Fatalf("by legacy masked label: %v", err)
		}

		p2, _ := provider.Find("aws-quick")
		if got, ok := p2.AccountConcurrencyOf("alice@example.com"); !ok || got != 2 {
			t.Fatalf("first concurrency = (%d, %v), want (2, true)", got, ok)
		}
		if got, ok := p2.AccountConcurrencyOf("bob@example.com"); !ok || got != 4 {
			t.Fatalf("second concurrency = (%d, %v), want (4, true)", got, ok)
		}
		if got := p2.AccountWeight("alice@example.com"); got != 3 {
			t.Fatalf("first weight = %d, want 3", got)
		}
		if got := provider.AccountCapOf("aws-quick", "alice@example.com"); got != 75 {
			t.Fatalf("first cap = %d, want 75", got)
		}
	})
}
