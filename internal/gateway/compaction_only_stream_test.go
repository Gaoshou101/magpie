package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A completed Codex Responses turn whose only output is a compaction
// item is the result, not an empty reply (#11821): the group's next
// member isn't asked, and the client gets the item once. Both ways it
// arrives — its own done event, and inside response.completed's output —
// and the reply wanted whole reads the same.
func TestCompactionOnlyStreamAnswers(t *testing.T) {
	doneItem := `{"type":"response.output_item.done","output_index":0,"item":{"type":"compaction","id":"cmp_test","encrypted_content":"synthetic-seal"}}`
	stream := func(withDone bool) string {
		ev := []string{
			"event: response.created\n" + `data: {"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`,
		}
		if withDone {
			ev = append(ev, "event: response.output_item.done\n"+"data: "+doneItem)
		}
		out := `[{"type":"compaction","id":"cmp_test","encrypted_content":"synthetic-seal"}]`
		ev = append(ev, "event: response.completed\n"+`data: {"type":"response.completed","response":{"id":"r","status":"completed","output":`+out+`,"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}}}`)
		return sse(ev...)
	}
	whole := `{"id":"r","status":"completed","output":[{"type":"compaction","id":"cmp_test","encrypted_content":"synthetic-seal"}],"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}}`
	for _, x := range []struct {
		name  string
		ctype string
		body  string
	}{
		{"done event", "text/event-stream", stream(true)},
		{"in completed output", "text/event-stream", stream(false)},
		{"whole", "application/json", whole},
	} {
		t.Run(x.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, x.ctype, x.body}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
			scriptedOn(t, "a", provider.Responses, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"group/g","stream":true,"input":"hi"}`))
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d: %s", rec.Code, rec.Body.String())
			}
			if a.n != 1 || b.n != 0 {
				t.Fatalf("a asked %d, b asked %d: %+v: %s", a.n, b.n, lastRoute(s).Tries, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "synthetic-seal") {
				t.Fatalf("the compaction item didn't reach the client: %s", rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), emptyReply) {
				t.Fatalf("read as an empty reply: %s", rec.Body.String())
			}
			if r := lastRoute(s); len(r.Tries) != 1 || r.Tries[0].Error != "" {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// An empty seal is no result: a compaction item without its
// encrypted_content still ends an empty reply (emptyEnded), and the
// group's next member answers. A reasoning-only reply stays empty too.
func TestUnsealedCompactionStillEmpty(t *testing.T) {
	for _, x := range []struct {
		name string
		body string
	}{
		{"no seal", `{"status":"completed","output":[{"type":"compaction","id":"cmp_test"}]}`},
		{"blank seal", `{"status":"completed","output":[{"type":"compaction","id":"cmp_test","encrypted_content":""}]}`},
		{"reasoning only", `{"status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"hm"}]}]}`},
	} {
		t.Run(x.name, func(t *testing.T) {
			if _, _, empty := readWhole([]byte(x.body)); !empty {
				t.Errorf("readWhole(%s) is no empty reply", x.body)
			}
		})
	}
}
