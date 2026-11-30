package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func legacyWithMaxOutput(proto provider.Protocol, body []byte, limit int) []byte {
	var v struct {
		MaxTokens           int `json:"max_tokens"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
		MaxOutputTokens     int `json:"max_output_tokens"`
		Thinking            *struct {
			Type   string `json:"type"`
			Budget int    `json:"budget_tokens"`
		} `json:"thinking"`
		GenerationConfig map[string]any `json:"generationConfig"`
	}
	if limit <= 0 || json.Unmarshal(body, &v) != nil {
		return body
	}
	fields := map[string]any{}
	switch proto {
	case provider.Chat:
		if v.MaxCompletionTokens > limit {
			fields["max_completion_tokens"] = limit
		}
		if v.MaxTokens > limit {
			fields["max_tokens"] = limit
		}
	case provider.Responses:
		if v.MaxOutputTokens > limit {
			fields["max_output_tokens"] = limit
		}
	case provider.Anthropic:
		if v.MaxTokens <= limit {
			return body
		}
		fields["max_tokens"] = limit
		if t := v.Thinking; t != nil && t.Type == "enabled" && t.Budget >= limit {
			if limit-1 >= 1024 {
				fields["thinking"] = map[string]any{"type": "enabled", "budget_tokens": limit - 1}
			} else {
				fields["thinking"] = map[string]any{"type": "disabled"}
			}
		}
	case provider.Gemini:
		if n, ok := v.GenerationConfig["maxOutputTokens"].(float64); ok && int(n) > limit {
			v.GenerationConfig["maxOutputTokens"] = limit
			fields["generationConfig"] = v.GenerationConfig
		}
	}
	if len(fields) == 0 {
		return body
	}
	return withFields(body, fields)
}

func TestWithMaxOutputReusesHeldBodyValidation(t *testing.T) {
	body := []byte(`{"model":"claude-x","max_tokens":4096,"messages":[{"role":"user","content":"` +
		strings.Repeat("a long prompt ", 6000) + `"}]}`)
	ctx, done := context.WithCancel(context.Background())
	defer done()
	holdBody(ctx, body)

	var sums, splits atomic.Int32
	fSum := func(data []byte) {
		if bytes.Equal(data, body) {
			sums.Add(1)
		}
	}
	fSplit := func(data []byte) {
		if bytes.Equal(data, body) {
			splits.Add(1)
		}
	}
	validHashed.Store(&fSum)
	topSplit.Store(&fSplit)
	t.Cleanup(func() {
		validHashed.Store(nil)
		topSplit.Store(nil)
	})
	scans := countScans(t, body)

	for range 4 {
		out := withMaxOutput(provider.Anthropic, body, 8192)
		if !bytes.Equal(out, body) || len(out) == 0 || &out[0] != &body[0] {
			t.Fatalf("no-op call rewrote or copied body")
		}
	}
	if n := sums.Load(); n != 0 {
		t.Fatalf("held body was hashed %d times, want 0", n)
	}
	if n := scans.Load(); n != 1 {
		t.Fatalf("held body was scanned %d times, want 1", n)
	}
	if n := splits.Load(); n != 1 {
		t.Fatalf("held body was split %d times, want 1", n)
	}
}

func TestWithMaxOutputChatIgnoresBoolThinking(t *testing.T) {
	body := []byte(`{"model":"deepseek-chat","max_tokens":64000,"thinking":true,"messages":[{"role":"user","content":"hi"}]}`)
	out := withMaxOutput(provider.Chat, body, 8192)
	var v struct {
		MaxTokens int  `json:"max_tokens"`
		Thinking  bool `json:"thinking"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if v.MaxTokens != 8192 || !v.Thinking {
		t.Fatalf("got max_tokens=%d thinking=%v, want 8192 true", v.MaxTokens, v.Thinking)
	}
}

func TestWithMaxOutputMatchesLegacyBehavior(t *testing.T) {
	longHistory := `,"messages":[{"role":"user","content":"` + strings.Repeat("x\\u003c 2.50 ", 800) + `"}]`
	cases := []struct {
		name  string
		proto provider.Protocol
		limit int
		body  string
	}{
		{"zero_limit", provider.Anthropic, 0, `{"max_tokens":99999}`},
		{"negative_limit", provider.Chat, -1, `{"max_tokens":99999`},
		{"malformed_truncated", provider.Chat, 8192, `{"max_tokens":99999`},
		{"malformed_trailing", provider.Anthropic, 8192, `{"max_tokens":99999} trailing`},
		{"non_object_array", provider.Responses, 8192, `[1,2,3]`},
		{"non_object_null", provider.Gemini, 8192, `null`},
		{"chat_absent_noop", provider.Chat, 8192, `{"model":"gpt-4o"` + longHistory + `}`},
		{"chat_under_noop", provider.Chat, 8192, `{"max_tokens":4096,"max_completion_tokens":8192` + longHistory + `}`},
		{"chat_clamp_both", provider.Chat, 8192, `{"max_tokens":16384,"max_completion_tokens":9000` + longHistory + `}`},
		{"chat_case_escaped_key", provider.Chat, 8192, `{"Max_Tokens":16384,"max\u005fcompletion\u005ftokens":12000}`},
		{"chat_duplicate_last_under", provider.Chat, 8192, `{"max_tokens":16384,"max_tokens":4096}`},
		{"chat_duplicate_last_over", provider.Chat, 8192, `{"max_tokens":4096,"max_tokens":16384}`},
		{"chat_wrong_type", provider.Chat, 8192, `{"max_tokens":"16384"}`},
		{"responses_absent_noop", provider.Responses, 8192, `{"model":"gpt-5"` + longHistory + `}`},
		{"responses_under_noop", provider.Responses, 8192, `{"max_output_tokens":8192` + longHistory + `}`},
		{"responses_clamp", provider.Responses, 8192, `{"max_output_tokens":32768` + longHistory + `}`},
		{"responses_duplicate_last_over", provider.Responses, 8192, `{"max_output_tokens":100,"max_output_tokens":32768}`},
		{"responses_wrong_type", provider.Responses, 8192, `{"max_output_tokens":true}`},
		{"anthropic_absent_noop", provider.Anthropic, 8192, `{"model":"claude"` + longHistory + `}`},
		{"anthropic_under_noop", provider.Anthropic, 8192, `{"max_tokens":8192,"thinking":{"type":"enabled","budget_tokens":9000}` + longHistory + `}`},
		{"anthropic_clamp_thinking_budget", provider.Anthropic, 8192, `{"max_tokens":16384,"thinking":{"type":"enabled","budget_tokens":8192}}`},
		{"anthropic_clamp_thinking_below_1024", provider.Anthropic, 1024, `{"max_tokens":16384,"thinking":{"type":"enabled","budget_tokens":1024}}`},
		{"anthropic_clamp_thinking_keeps_under", provider.Anthropic, 1024, `{"max_tokens":16384,"thinking":{"type":"enabled","budget_tokens":1023}}`},
		{"anthropic_duplicate_thinking", provider.Anthropic, 8192, `{"max_tokens":16384,"thinking":{"type":"enabled","budget_tokens":9000},"thinking":{"type":"disabled"}}`},
		{"anthropic_wrong_thinking_type", provider.Anthropic, 8192, `{"max_tokens":16384,"thinking":"bad"}`},
		{"gemini_absent_noop", provider.Gemini, 8192, `{"model":"gemini"` + longHistory + `}`},
		{"gemini_under_noop", provider.Gemini, 8192, `{"generationConfig":{"maxOutputTokens":8192,"temperature":0.7}` + longHistory + `}`},
		{"gemini_clamp", provider.Gemini, 8192, `{"generationConfig":{"maxOutputTokens":16384,"temperature":0.7,"stopSequences":["END"]}` + longHistory + `}`},
		{"gemini_duplicate_gc", provider.Gemini, 8192, `{"generationConfig":{"maxOutputTokens":16384},"generationConfig":{"temperature":0.5}}`},
		{"gemini_wrong_gc_type", provider.Gemini, 8192, `{"generationConfig":"bad"}`},
		{"gemini_wrong_mot_type", provider.Gemini, 8192, `{"generationConfig":{"maxOutputTokens":"16384"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			want := legacyWithMaxOutput(tc.proto, raw, tc.limit)
			got := withMaxOutput(tc.proto, raw, tc.limit)
			wantNoop := len(want) > 0 && &want[0] == &raw[0]
			gotNoop := len(got) > 0 && &got[0] == &raw[0]
			if wantNoop != gotNoop {
				t.Fatalf("noop mismatch: gotNoop=%v wantNoop=%v", gotNoop, wantNoop)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("output mismatch:\ngot:  %s\nwant: %s", got, want)
			}
		})
	}
}

func benchBody(size int, tail string) []byte {
	pad := strings.Repeat("word ", max(1, (size-len(tail)-128)/5))
	return []byte(`{"model":"bench-model","messages":[{"role":"user","content":"` + pad + `"}]` + tail + `}`)
}

func BenchmarkWithMaxOutput(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64KiB", 64 << 10},
		{"1MiB", 1 << 20},
		{"8MiB", 8 << 20},
	}
	for _, sz := range sizes {
		b.Run("absent_noop/"+sz.name, func(b *testing.B) {
			body := benchBody(sz.size, "")
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				out := withMaxOutput(provider.Anthropic, body, 8192)
				if len(out) != len(body) {
					b.Fatal("unexpected rewrite")
				}
			}
		})
		b.Run("under_cap_held/"+sz.name, func(b *testing.B) {
			body := benchBody(sz.size, `,"max_tokens":4096`)
			ctx, done := context.WithCancel(context.Background())
			defer done()
			holdBody(ctx, body)
			// warm held validation once as gateway decode path does
			_ = jsonValid(body)
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				out := withMaxOutput(provider.Anthropic, body, 8192)
				if len(out) != len(body) {
					b.Fatal("unexpected rewrite")
				}
			}
		})
	}
}
