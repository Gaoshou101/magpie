package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestGroupImageURLCountCapFailsOverWithoutCoolingMember(t *testing.T) {
	fresh(t)
	const reqBody = `{"model":"group/g","messages":[{"role":"user","content":[{"type":"text","text":"read"},{"type":"image_url","image_url":{"url":"https://example.com/1.png"}}]}]}`
	const errBody = `{"error":{"message":"This request names 11 https image URLs; at most 8 are fetched per request. Send the others, earlier turns' images among them, as base64 data URLs.","type":"invalid_request_error","code":"bad_request","param":"messages"}}`

	a := &scripted{replies: []reply{
		{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-a"},"finish_reason":"stop"}]}`},
		{400, "", errBody},
		{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-a"},"finish_reason":"stop"}]}`},
	}}
	b := &scripted{replies: []reply{
		{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-b"},"finish_reason":"stop"}]}`},
	}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	if code, body := postAs(t, s, "", reqBody); code != 200 || !strings.Contains(body, "from-a") || a.n != 1 || b.n != 0 {
		t.Fatalf("first ask: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	if code, body := postAs(t, s, "", reqBody); code != 200 || !strings.Contains(body, "from-b") || a.n != 2 || b.n != 1 {
		t.Fatalf("image URL count cap did not fail over to sibling: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	tries := lastRoute(s).Tries
	if len(tries) != 2 || tries[0].Status != 400 || (tries[0].Rest != nil && tries[0].Rest.By != "off") {
		t.Fatalf("image URL count cap did not fail over without cooling member: %+v", tries)
	}
	if code, body := postAs(t, s, "", reqBody); code != 200 || !strings.Contains(body, "from-a") || a.n != 3 || b.n != 1 {
		t.Fatalf("member did not serve a later request: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
}

func TestImageURLCountCapSkipsTheProvidersOtherKeys(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var keys []string
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		keys = append(keys, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"Command Code Plan: This request names 11 https image URLs; at most 8 are fetched per request. Send the others, earlier turns' images among them, as base64 data URLs.","type":"invalid_request_error"}}`)
	}))
	t.Cleanup(a.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k1", Keys: []provider.KeyAccount{{Name: "Second", Key: "k2"}},
		Chat: a.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "", `{"choices":[{"message":{"role":"assistant","content":"from-b"},"finish_reason":"stop"}]}`}}}
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	mu.Lock()
	defer mu.Unlock()
	if len(keys) > 1 {
		t.Fatalf("%d %s (a's keys %v, b %d): the request went to the provider's other key", code, body, keys, b.n)
	}
	if code != 200 || !strings.Contains(body, "from-b") || len(keys) != 1 || b.n != 1 {
		t.Fatalf("%d %s (a's keys %v, b %d): did not fail over to sibling", code, body, keys, b.n)
	}
}

func TestImageURLCountCapClassification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"command code url count cap", 400, `{"error":{"message":"This request names 11 https image URLs; at most 8 are fetched per request. Send the others, earlier turns' images among them, as base64 data URLs."}}`, true},
		{"wrapped provider prefix", 400, `{"error":{"message":"Command Code Plan: {\"error\":{\"message\":\"This request names 11 https image URLs; at most 8 are fetched per request.\"}}"}}`, true},
		{"422 status", 422, `{"error":{"message":"This request names 9 https image URLs; at most 8 are fetched per request."}}`, true},
		{"ordinary invalid request", 400, `{"error":{"message":"messages: field required"}}`, false},
		{"unrelated image count error", 400, `{"error":{"message":"Maximum images per request is 4"}}`, false},
		{"context overflow", 400, `{"error":{"message":"This request names 11 https image URLs; at most 8 are fetched per request. Request exceeds the model context length"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := retryable(tc.status, []byte(tc.body)); got != tc.want {
				t.Fatalf("retryable(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
			if got := imageURLCountRefused(tc.status, []byte(tc.body)); got != tc.want {
				t.Fatalf("imageURLCountRefused(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
		})
	}
}
