package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A relay's HTTP 200 that is only an error beside a whitespace-only
// placeholder (" ") is no answer (#10002): taken for a reply, it went to
// the agent, and the group's next member was never asked. So a whole 200
// whose content blocks are blank fails as its error's own status would,
// and a stream whose only text so far is blank keeps its hold until a
// word, a call or an error arrives.

// carriedPlaceholder is #10002's body, as the relay sent it whole: a
// blank text block, no output tokens, and the failure said beside it.
const carriedPlaceholder = `{"id":"msg_resp_dd3d","model":"m","content":[{"type":"text","text":" "}],"usage":{"input_tokens":109138,"output_tokens":0},"error":{"code":"upstream_error","message":"Upstream request failed","type":"api_error"}}`

func TestErrorReplyTakesABlankPlaceholderForAnError(t *testing.T) {
	status, msg, ok := errorReply([]byte(carriedPlaceholder))
	if !ok || status != 502 || !strings.Contains(msg, "Upstream request failed") {
		t.Errorf("errorReply(carriedPlaceholder) = %d %q %v, want 502 with its words", status, msg, ok)
	}
	// a reply that said something beside an error is still a reply
	if _, _, ok := errorReply([]byte(`{"content":[{"type":"text","text":"hello"}],"error":{"message":"late error"}}`)); ok {
		t.Errorf("a reply that said something beside an error: content wins")
	}
	// only blocks the reply itself names as text, blank, are no reply:
	// a tool call's, an image's, and unreadable blocks all still say
	for _, body := range []string{
		`{"content":[{"type":"tool_use","id":"t1","name":"w","input":{}}],"error":{"message":"late error"}}`,
		`{"content":[{"type":"image","source":{"type":"base64","data":"x"}}],"error":{"message":"late error"}}`,
		`{"content":[{"type":"text","text":" "},{"type":"tool_use","id":"t1","name":"w","input":{}}],"error":{"message":"late error"}}`,
		`{"content":[{"type":"text","text":""},{"type":"text","text":"real"}],"error":{"message":"late error"}}`,
		`{"content":"a plain string","error":{"message":"late error"}}`,
	} {
		if _, _, ok := errorReply([]byte(body)); ok {
			t.Errorf("errorReply(%s) took a reply with real content for an error", body)
		}
	}
}

func TestBlankPlaceholderWholeReplyFailsOverToTheNextMember(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "", carriedPlaceholder}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	threeGroup(t, a, b, &scripted{})
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || b.n != 1 {
		t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
	}
}

func TestBlankPlaceholderStreamFailsOverToTheNextMember(t *testing.T) {
	fresh(t)
	// the same failure as a stream: a blank text delta, then the error
	blank := sse(`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" "}}`,
		`data: {"type":"error","error":{"type":"api_error","message":"Upstream request failed"}}`)
	a := &scripted{replies: []reply{{200, "text/event-stream", blank}}}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	threeGroup(t, a, b, &scripted{})
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/g","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
	code, body := rec.Code, rec.Body.String()
	if code != 200 || !strings.Contains(body, "from b") || strings.Contains(body, "Upstream request failed") {
		t.Fatalf("%d %s", code, body)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Status != 502 {
		t.Fatalf("tries: %+v", r.Tries)
	}
}

// A stream that goes on to say something after its blank delta is a
// reply, not a failure: the hold must not swallow real words.
func TestBlankLeadThenRealTextStaysTheAnswer(t *testing.T) {
	fresh(t)
	lead := sse(`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant"}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":" "}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"real words"}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`)
	a := &scripted{replies: []reply{{200, "text/event-stream", lead}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
	code, body := rec.Code, rec.Body.String()
	if code != 200 || !strings.Contains(body, "real words") {
		t.Fatalf("%d %s", code, body)
	}
}
