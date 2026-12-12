package gateway

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #9908 (X-SCI-TECH): Command Code Plan refuses a large turn once with a 400
// "The provider rejected this request (type: invalid_request_error)." — asked
// again a minute later at the same size it answers 200 — and the one failure
// ends the turn. The words name nothing, so no reader of failure() matches
// them and the member is the last one left. A retry that answers 200 is the
// only fact there is, so the same one is tried again, as Command Code's upload
// timeout is (bodyArrivalTimeout, #9146).
//
// The vendor says it without a name: the "Command Code Plan: " a try's trace
// shows is magpie's, added when the try is told (nameOnce).
const commandCodeRejectedError = `{"error":{"message":"The provider rejected this request (type: invalid_request_error)."}}`

func TestCommandCodeRejectedPassing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		header http.Header
		again  int
		want   bool
		wait   time.Duration
	}{
		{"first retry", 400, commandCodeRejectedError, nil, 0, true, retryPause},
		{"second retry", 400, commandCodeRejectedError, nil, 1, true, 2 * retryPause},
		{"retry limit", 400, commandCodeRejectedError, nil, lastRetries, false, 0},
		{"retry after", 400, commandCodeRejectedError, http.Header{"Retry-After": {"2"}}, 0, true, 2 * time.Second},
		{"too long", 400, commandCodeRejectedError, http.Header{"Retry-After": {"3600"}}, 0, false, 0},
		{"remote already retried", 400, commandCodeRejectedError, http.Header{answeredThereHeader: {"remote"}}, 0, false, 0},
		{"other status", 422, commandCodeRejectedError, nil, 0, false, 0},
		{"named by magpie, not the vendor", 400, `{"error":{"message":"Command Code Plan: The provider rejected this request (type: invalid_request_error)."}}`, nil, 0, false, 0},
		{"other vendor's words", 400, `{"error":{"message":"The provider rejected this request (type: invalid_command_request_error)."}}`, nil, 0, false, 0},
		{"quoted message", 400, `{"error":{"code":"invalid_request","message":"Invalid prompt: The provider rejected this request (type: invalid_request_error)."}}`, nil, 0, false, 0},
		{"message outside error", 400, `{"error":{"code":"invalid_request","message":"Bad request"},"message":"The provider rejected this request (type: invalid_request_error)."}`, nil, 0, false, 0},
		{"body arrival timeout still passes", 400, bodyArrivalError, nil, 0, true, retryPause},
		{"plain text", 400, "The provider rejected this request (type: invalid_request_error).", nil, 0, false, 0},
		{"malformed json", 400, commandCodeRejectedError[:len(commandCodeRejectedError)-1], nil, 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wait, got := passing(tc.status, tc.header, []byte(tc.body), tc.again)
			if got != tc.want || got && wait != tc.wait {
				t.Fatalf("passing = (%v, %v), want (%v, %v)", wait, got, tc.want, tc.wait)
			}
		})
	}
}

func TestCommandCodeRejectedRetriesTheSameMember(t *testing.T) {
	for _, model := range []string{"a/m", "group/g"} {
		for _, tc := range []struct {
			name    string
			replies []reply
			code    int
			calls   int
		}{
			{"recovers", []reply{{400, "", commandCodeRejectedError}, {200, "", chatOK}}, 200, 2},
			{"bounded", []reply{{400, "", commandCodeRejectedError}}, 400, 3},
			{"invalid request", []reply{{400, "", `{"error":{"code":"invalid_request","message":"messages: field required"}}`}}, 400, 1},
		} {
			t.Run(tc.name+"/"+model, func(t *testing.T) {
				fresh(t)
				up := &scripted{replies: tc.replies}
				scriptedOn(t, "a", provider.Chat, up)
				if model == "group/g" {
					if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m"}, Routing: provider.Ordered}); err != nil {
						t.Fatal(err)
					}
				}
				code, body := postAs(t, New(), "", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)
				if code != tc.code || up.n != tc.calls {
					t.Fatalf("status %d after %d calls, want %d after %d: %s", code, up.n, tc.code, tc.calls, body)
				}
				if tc.code == 200 && !strings.Contains(body, "hello") {
					t.Fatalf("recovered reply missing: %s", body)
				}
			})
		}
	}
}
