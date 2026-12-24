package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// fylcr on Discord (#10346): supportsOpenAIGrammarTools: false, set by
// hand on one of magpie's models in Pi's models.json, was written back to
// true at magpie's next sync. A compat the user set on their own stays,
// as an api they set does: told apart by what magpie has wanted there.
func TestPiKeepsACompatSetByHand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	// magpie's provider block as it writes it: a Responses model whose
	// compat says grammar tools, beside a Chat one
	block := func() any {
		return map[string]any{
			"api":  "openai-completions",
			"name": "magpie",
			"models": []map[string]any{
				{"id": "relay/glm-4.6", "name": "GLM", "reasoning": false},
				{"id": "relay/gpt-6.3-astra", "name": "GPT", "reasoning": false,
					"compat": map[string]any{"supportsStrictMode": true, "supportsOpenAIGrammarTools": true}},
			},
		}
	}
	// one sync, as magpie runs it: the block it wants, kept where the
	// user's own is, then written whole
	sync := func(t *testing.T) {
		t.Helper()
		v := block()
		piAPIsKept(path, v)
		b, err := json.Marshal(map[string]any{"providers": map[string]any{"magpie": v}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setFile := func(t *testing.T, body string) {
		t.Helper()
		writeFile(t, path, body)
	}
	setFile(t, `{"providers":{"magpie":{"name":"magpie","api":"openai-completions","models":[{"id":"relay/glm-4.6","name":"GLM"},{"id":"relay/gpt-6.3-astra","name":"GPT","compat":{"supportsStrictMode":true,"supportsOpenAIGrammarTools":true}}]}}}`)
	sync(t)
	sync(t)
	// magpie's own compat, untouched, is what it wants
	if got := fileCompat(t, path, 1); got != `{"supportsOpenAIGrammarTools":true,"supportsStrictMode":true}` {
		t.Fatalf("magpie's own compat was not written as it wants: %s", got)
	}

	// set by hand: grammar tools off, one key of magpie's flipped; it
	// stays through syncs
	if err := edit.SetJSON(path, edit.KV{Path: "providers.magpie.models.1.compat.supportsOpenAIGrammarTools", Value: false}); err != nil {
		t.Fatal(err)
	}
	sync(t)
	sync(t)
	if got := fileCompat(t, path, 1); got != `{"supportsOpenAIGrammarTools":false,"supportsStrictMode":true}` {
		t.Fatalf("a compat set by hand was written back: %s", got)
	}

	// a key added by hand stays too
	if err := edit.SetJSON(path, edit.KV{Path: "providers.magpie.models.1.compat.myOwn", Value: "keep"}); err != nil {
		t.Fatal(err)
	}
	sync(t)
	if got := fileCompat(t, path, 1); got != `{"myOwn":"keep","supportsOpenAIGrammarTools":false,"supportsStrictMode":true}` {
		t.Fatalf("a compat key added by hand was dropped: %s", got)
	}

	// taken away by hand: magpie's again
	if err := edit.DelJSON(path, "providers.magpie.models.1.compat"); err != nil {
		t.Fatal(err)
	}
	sync(t)
	if got := fileCompat(t, path, 1); got != `{"supportsOpenAIGrammarTools":true,"supportsStrictMode":true}` {
		t.Fatalf("magpie's compat did not come back: %s", got)
	}

	// the model beside it, untouched, follows magpie as before
	if got := fileCompat(t, path, 0); got != "" {
		t.Fatalf("the Chat model was given a compat of its own: %s", got)
	}

	// magpie's own compat of an earlier sync (its record knows it) is not
	// taken for the user's when magpie's want changes: the file follows
	wanted := block()
	ms := wanted.(map[string]any)["models"].([]map[string]any)
	ms[1]["compat"] = map[string]any{"supportsStrictMode": true} // a new shape of magpie's own
	v := wanted
	piAPIsKept(path, v)
	b, err := json.Marshal(map[string]any{"providers": map[string]any{"magpie": v}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := fileCompat(t, path, 1); got != `{"supportsStrictMode":true}` {
		t.Fatalf("magpie's own compat of an earlier sync was kept from its file: %s", got)
	}
}

// fileCompat is the compat magpie's i-th model carries in the file at
// path, as JSON, or "" when it names none.
func fileCompat(t *testing.T, path string, i int) string {
	t.Helper()
	raw, _ := edit.GetJSON(path, "providers.magpie.models."+string(rune('0'+i))+".compat")
	return raw
}

// A Chat model on a Responses pick the user takes back loses the strict
// mode magpie had put there, even when this magpie has no record of it
// yet (an upgrade): with no record the compat is magpie's, not theirs.
func TestPiTakesItsStrictBackWithoutARecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	// a Chat model whose strict mode a previous magpie put there, the
	// provider back on completions by hand: magpie wants no compat
	setFile := func(t *testing.T, body string) {
		t.Helper()
		writeFile(t, path, body)
	}
	setFile(t, `{"providers":{"magpie":{"name":"magpie","api":"openai-completions","models":[{"id":"relay/glm-4.6","name":"GLM","compat":{"supportsStrictMode":true}}]}}}`)
	v := map[string]any{
		"api":    "openai-completions",
		"name":   "magpie",
		"models": []map[string]any{{"id": "relay/glm-4.6", "name": "GLM", "reasoning": false}},
	}
	piAPIsKept(path, v)
	if _, has := v["models"].([]map[string]any)[0]["compat"]; has {
		t.Fatalf("a strict mode magpie has no record of was kept: %v", v["models"].([]map[string]any)[0])
	}
}

// One key flipped by hand does not freeze the others: magpie's own keys
// follow what magpie wants beside the user's key.
func TestPiACompatKeyByHandLeavesTheOthersMagpies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	block := func(strict bool) any {
		return map[string]any{
			"api":  "openai-completions",
			"name": "magpie",
			"models": []map[string]any{
				{"id": "relay/gpt-6.3-astra", "name": "GPT", "reasoning": false,
					"compat": map[string]any{"supportsStrictMode": strict, "supportsOpenAIGrammarTools": true}},
			},
		}
	}
	sync := func(t *testing.T, v any) {
		t.Helper()
		piAPIsKept(path, v)
		b, err := json.Marshal(map[string]any{"providers": map[string]any{"magpie": v}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, path, `{"providers":{"magpie":{"name":"magpie","api":"openai-completions","models":[{"id":"relay/gpt-6.3-astra","name":"GPT","compat":{"supportsStrictMode":true,"supportsOpenAIGrammarTools":true}}]}}}`)
	sync(t, block(true))
	// the user flips one key
	if err := edit.SetJSON(path, edit.KV{Path: "providers.magpie.models.0.compat.supportsOpenAIGrammarTools", Value: false}); err != nil {
		t.Fatal(err)
	}
	// magpie's want for strict mode changes with a new shape of its own
	sync(t, block(false))
	if got := fileCompat(t, path, 0); got != `{"supportsOpenAIGrammarTools":false,"supportsStrictMode":false}` {
		t.Fatalf("the user's key froze magpie's own: %s", got)
	}
}

// The first sync of a magpie that has never recorded a compat yet (an
// upgrade): what magpie's older code wrote there — the shapes
// piResponsesCompat has always said — is magpie's and moves; a flag the
// user turned off by hand in that same file stays off.
func TestPiFirstSyncTakesItsOwnShapesNotTheirs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	block := func() any {
		return map[string]any{
			"api":  "openai-completions",
			"name": "magpie",
			"models": []map[string]any{
				{"id": "relay/gpt-6.3-astra", "name": "GPT", "reasoning": false,
					"compat": map[string]any{"supportsStrictMode": true, "supportsOpenAIGrammarTools": true}},
			},
		}
	}
	sync := func(t *testing.T, v any) {
		t.Helper()
		piAPIsKept(path, v)
		b, err := json.Marshal(map[string]any{"providers": map[string]any{"magpie": v}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// the file magpie's older code left: its own defaults on the model,
	// and one flag the user turned off after the last sync
	writeFile(t, path, `{"providers":{"magpie":{"name":"magpie","api":"openai-completions","models":[{"id":"relay/gpt-6.3-astra","name":"GPT","compat":{"supportsStrictMode":true,"supportsOpenAIGrammarTools":false}}]}}}`)
	sync(t, block())
	if got := fileCompat(t, path, 0); got != `{"supportsOpenAIGrammarTools":false,"supportsStrictMode":true}` {
		t.Fatalf("a flag the user turned off was written back at the first sync: %s", got)
	}
	// and taken out by hand later, magpie's comes back
	if err := edit.DelJSON(path, "providers.magpie.models.0.compat"); err != nil {
		t.Fatal(err)
	}
	sync(t, block())
	if got := fileCompat(t, path, 0); got != `{"supportsOpenAIGrammarTools":true,"supportsStrictMode":true}` {
		t.Fatalf("magpie's own compat did not come back: %s", got)
	}
}
