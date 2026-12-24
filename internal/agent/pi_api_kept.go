package agent

import (
	"encoding/json"
	"slices"

	"github.com/yetone/magpie/internal/edit"
)

// The API Pi asks magpie's models on, set by hand in Pi's models.json,
// stays (xiaomanweiman on X): T3 Code's Pi runs a provider on
// openai-completions with all of its 71 tools in the context and on
// openai-responses with 3, loading the rest when asked, so they set
// providers.magpie.api to openai-responses, and the next sync wrote
// openai-completions back. Pi reads an api for the provider and one for
// each model (docs/models.md), both theirs to set.
//
// As with a reply limit (output_kept.go), a value in the file is told
// apart by what magpie has wanted there: the stash keeps, per file, the
// APIs magpie handed the provider and each model (apisWantedKey), and one
// in the file that is none of them is the user's. A model's api the user
// set keeps its baseUrl and compat as the file has them, which go with it
// (anthropic-messages is asked at the gateway's root, not /v1). With no
// record, a model's is magpie's (unknown); the provider's has only ever
// been openai-completions, so a record of that is taken as given. Only an
// api the file names can be the user's.

// apisWantedKey is where the stash keeps the APIs magpie has wanted in
// the Pi models.json at path, as JSON: {model: [api, …]}, the provider's
// under piProviderAPI, a model left on the provider's as "".
func apisWantedKey(path string) string { return "api:" + path + ":wanted" }

// compatsWantedKey is where the stash keeps the compat values magpie has
// wanted for each model there, as JSON: {model: {key: [value, …]}}, each
// value as magpie writes it. A key of the file's compat whose value is
// none of them, where magpie wants none of its own either, is the user's
// (fylcr on Discord, #10346).
func compatsWantedKey(path string) string { return "compat:" + path + ":wanted" }

// wantedCompats is the record the Pi models.json at path holds of the
// compat values magpie has wanted, per model and key.
func wantedCompats(path string) map[string]map[string][]string {
	out := map[string]map[string][]string{}
	if s := stashShared()[compatsWantedKey(path)]; s != "" {
		json.Unmarshal([]byte(s), &out)
	}
	return out
}

// keyWanted is whether magpie has wanted value v at key k of the model's
// compat before, in any sync it ran.
func keyWanted(rec map[string][]string, k string, v any) bool {
	if rec == nil {
		return false
	}
	b, _ := json.Marshal(v)
	return slices.Contains(rec[k], string(b))
}

// piProviderAPI is the provider's own api in apisWantedKey's record.
const piProviderAPI = "*"

// piAPIsKept keeps in v, the block magpie writes for its provider in the
// Pi models.json at path, an api the user set there for the provider or a
// model, and records what v wants as wanted.
func piAPIsKept(path string, v any) {
	block, _ := v.(map[string]any)
	if block == nil {
		return
	}
	ms, _ := block["models"].([]map[string]any)
	var file struct {
		API    *string                      `json:"api"`
		Models []map[string]json.RawMessage `json:"models"`
	}
	raw, inFile := edit.GetJSON(path, "providers."+magpieID)
	if !inFile || json.Unmarshal([]byte(raw), &file) != nil {
		inFile = false
	}
	have := map[string]map[string]json.RawMessage{}
	for _, m := range file.Models {
		var id string
		if json.Unmarshal(m["id"], &id) == nil && id != "" {
			have[id] = m
		}
	}

	rec := map[string][]string{}
	if s := stashShared()[apisWantedKey(path)]; s != "" && json.Unmarshal([]byte(s), &rec) != nil {
		rec = map[string][]string{}
	}
	next := map[string][]string{}
	want := func(id, w string) {
		was := rec[id]
		if !slices.Contains(was, w) {
			was = append(slices.Clone(was), w)
			if len(was) > outputsRemembered {
				was = was[len(was)-outputsRemembered:]
			}
		}
		next[id] = was
	}

	// the provider's
	if _, known := rec[piProviderAPI]; !known {
		rec[piProviderAPI] = []string{"openai-completions"}
	}
	w, _ := block["api"].(string)
	if inFile && file.API != nil && *file.API != "" && *file.API != w && !slices.Contains(rec[piProviderAPI], *file.API) {
		block["api"] = *file.API
	}
	want(piProviderAPI, w)
	provAPI, _ := block["api"].(string)

	// each model's
	compatRecs := wantedCompats(path)
	for _, e := range ms {
		id, _ := e["id"].(string)
		if id == "" {
			continue
		}
		w, _ := e["api"].(string)
		f, ok := have[id]
		var fAPI string
		if ok && f["api"] != nil && json.Unmarshal(f["api"], &fAPI) != nil {
			ok = false
		}
		// an api the file lacks is magpie's: an older magpie's file, or one
		// taken out by hand, which leaves the model on the provider's
		userAPI := false
		if was, known := rec[id]; ok && known && fAPI != "" && fAPI != w && !slices.Contains(was, fAPI) {
			userAPI = true
			for _, k := range []string{"api", "baseUrl", "compat"} {
				delete(e, k)
				var x any
				if f[k] != nil && json.Unmarshal(f[k], &x) == nil {
					e[k] = x
				}
			}
		}
		want(id, w)
		// a compat the user set on their own stays, as an api they set does
		// (#10346): key by key, told apart by what magpie has wanted there
		// — fylcr turned supportsOpenAIGrammarTools off by hand and the
		// next sync wrote it back. A key whose value magpie wants, or has
		// wanted there before, is magpie's and follows the want; a key it
		// has never wanted in any shape is the user's and stays beside
		// magpie's own. With no record at all the compat is magpie's, as
		// an api with none is: a shape magpie wrote before this record
		// began is not mistaken for theirs when the want moves.
		wc, _ := e["compat"].(map[string]any)
		crec := compatRecs[id]
		if crec == nil {
			crec = map[string][]string{}
		}
		out := map[string]any{}
		userKeys := map[string]bool{}
		for k, v := range wc {
			out[k] = v
		}
		if userAPI {
			// the compat goes with the api the user picked, theirs whole
			// (the api branch above has put the file's back): only what
			// magpie wants is recorded, so none of theirs does
			for k, v := range wc {
				b, _ := json.Marshal(v)
				if !slices.Contains(crec[k], string(b)) {
					was := append(slices.Clone(crec[k]), string(b))
					if len(was) > outputsRemembered {
						was = was[len(was)-outputsRemembered:]
					}
					crec[k] = was
				}
			}
			compatRecs[id] = crec
		} else if ok && f["compat"] != nil {
			var fc map[string]any
			if json.Unmarshal(f["compat"], &fc) == nil {
				for k, fv := range fc {
					if wv, want := wc[k]; want && compatSame(wv, fv) {
						continue // magpie's own key, as it wants it
					}
					if keyWanted(crec, k, fv) {
						continue // magpie wrote it before: follow the new want
					}
					if legacyCompat(k, fv) {
						continue // a shape magpie's older code put there
					}
					out[k] = fv // the user's own key
					userKeys[k] = true
				}
			}
		}
		// a model left on a provider the user put on Responses is asked
		// there too: pi-ai says strict: false on a tool only when the
		// model's compat says so, as magpie's own Responses models do
		// (piModelJSON, #3055). What magpie puts out this way is its own,
		// recorded below, so a pick taken back takes it away again.
		if e["api"] == nil && provAPI == "openai-responses" {
			if _, set := out["supportsStrictMode"]; !set {
				out["supportsStrictMode"] = true
			}
		}
		if len(out) == 0 {
			delete(e, "compat")
		} else {
			e["compat"] = out
		}
		// what magpie's own output holds is what is recorded, key by key:
		// a key the user set must never enter the record, or the next sync
		// would take it for magpie's and write it over
		for k, v := range out {
			if userKeys[k] {
				continue
			}
			b, _ := json.Marshal(v)
			if !slices.Contains(crec[k], string(b)) {
				was := crec[k]
				was = append(was, string(b))
				if len(was) > outputsRemembered {
					was = was[len(was)-outputsRemembered:]
				}
				crec[k] = was
			}
		}
		compatRecs[id] = crec
	}

	if b, _ := json.Marshal(next); string(b) != stashShared()[apisWantedKey(path)] {
		stash(map[string]string{apisWantedKey(path): string(b)})
	}
	if b, _ := json.Marshal(compatRecs); string(b) != stashShared()[compatsWantedKey(path)] {
		stash(map[string]string{compatsWantedKey(path): string(b)})
	}
}

// legacyCompat is whether key k holding value v is one of the shapes
// piResponsesCompat's older code wrote for a Responses model, which a
// magpie before this record began may have put in the file: its own,
// though no sync of this magpie has wanted it there yet.
func legacyCompat(k string, v any) bool {
	b, _ := json.Marshal(v)
	switch k {
	case "supportsStrictMode":
		return string(b) == "true"
	case "supportsOpenAIGrammarTools":
		return string(b) == "true"
	}
	return false
}

// compatSame is whether a and b are the same compat value, as JSON.
func compatSame(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}
