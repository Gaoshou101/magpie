package provider

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func legacySessionHeaders(h http.Header, body []byte) {
	h.Del("session_id")
	h.Del("conversation_id")
	var v struct {
		Key string `json:"prompt_cache_key"`
	}
	json.Unmarshal(body, &v)
	if v.Key != "" {
		h.Set("session-id", v.Key)
		h.Set("thread-id", v.Key)
	}
}

func TestSessionHeadersMatchesLegacy(t *testing.T) {
	pad := strings.Repeat(`{"type":"message","role":"user","content":[{"type":"input_text","text":"hello world"}]},`, 50)
	cases := []struct {
		name string
		body string
		pre  map[string]string
	}{
		{"absent_key", `{"model":"gpt-6.2-sol","input":[` + pad + `{"role":"user","content":"end"}]}`, map[string]string{"session-id": "keep", "thread-id": "keep", "session_id": "drop", "conversation_id": "drop"}},
		{"present_key", `{"model":"gpt-6.2-sol","prompt_cache_key":"thr-1","input":[` + pad + `{}]}`, map[string]string{"session_id": "drop", "conversation_id": "drop"}},
		{"empty_key", `{"prompt_cache_key":""}`, map[string]string{"session-id": "keep", "thread-id": "keep"}},
		{"null_key", `{"prompt_cache_key":null}`, map[string]string{"session-id": "keep"}},
		{"case_and_escaped_key", `{"Prompt\u005fCache_Key":"thr-esc"}`, nil},
		{"escaped_value", `{"prompt_cache_key":"a\nb\"c"}`, nil},
		{"duplicate_keys_last_wins", `{"prompt_cache_key":"first","prompt_cache_key":"second"}`, nil},
		{"duplicate_keys_last_empty", `{"prompt_cache_key":"first","prompt_cache_key":""}`, map[string]string{"session-id": "keep"}},
		{"duplicate_keys_last_null", `{"prompt_cache_key":"first","prompt_cache_key":null}`, nil},
		{"malformed_truncated", `{"prompt_cache_key":"thr-bad"`, nil},
		{"malformed_trailing", `{"prompt_cache_key":"thr-bad"} x`, nil},
		{"malformed_later_field", `{"prompt_cache_key":"thr-bad","input":[1,]}`, nil},
		{"wrong_type_number", `{"prompt_cache_key":123}`, nil},
		{"wrong_type_after_string", `{"prompt_cache_key":"thr-1","prompt_cache_key":123}`, nil},
		{"non_object_null", `null`, map[string]string{"session-id": "keep"}},
		{"non_object_array", `[1,2,3]`, map[string]string{"session-id": "keep"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mk := func() http.Header {
				h := http.Header{}
				for k, v := range tc.pre {
					h.Set(k, v)
				}
				return h
			}
			want := mk()
			got := mk()
			legacySessionHeaders(want, []byte(tc.body))
			sessionHeaders(got, []byte(tc.body))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("headers mismatch:\ngot:  %v\nwant: %v", got, want)
			}
		})
	}
}

func TestTopStringFieldZeroAllocs(t *testing.T) {
	body := []byte(`{"model":"gpt-6.2-sol","input":[{"type":"message","role":"user","content":"` +
		strings.Repeat("prompt context ", 4000) + `"}]}`)
	allocs := testing.AllocsPerRun(5, func() {
		if k, ok := topStringField(body, "prompt_cache_key"); !ok || k != "" {
			t.Fatalf("got (%q, %v), want empty true", k, ok)
		}
	})
	if allocs != 0 {
		t.Fatalf("topStringField allocated %v times on absent-key body, want 0", allocs)
	}
}

func BenchmarkSessionHeaders(b *testing.B) {
	makeBody := func(size int, tail string) []byte {
		pad := strings.Repeat("word ", max(1, (size-len(tail)-128)/5))
		return []byte(`{"model":"gpt-6.2-sol","input":[{"role":"user","content":"` + pad + `"}]` + tail + `}`)
	}
	for _, sz := range []struct {
		name string
		size int
	}{
		{"short", 512},
		{"1MiB", 1 << 20},
		{"8MiB", 8 << 20},
	} {
		b.Run("present/"+sz.name, func(b *testing.B) {
			body := makeBody(sz.size, `,"prompt_cache_key":"thread-bench"`)
			h := http.Header{}
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				sessionHeaders(h, body)
			}
		})
		b.Run("absent/"+sz.name, func(b *testing.B) {
			body := makeBody(sz.size, "")
			h := http.Header{}
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				sessionHeaders(h, body)
			}
		})
	}
}
