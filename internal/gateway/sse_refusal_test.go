package gateway

import "testing"

// bailianRefusedFrame is the body Bailian's Token Plan endpoint answers a
// 400 content-inspection refusal with (buddha68's #11736, word for word):
// an SSE frame, event:error with the error object on its data line, so the
// whole body is not JSON and policyRefusal read none of it. The group's
// next member was never asked, a 400 the content caused going as one the
// request's shape did.
const bailianRefusedFrame = "event:error\ndata: {\"request_id\":\"64ed766e-cb6d-9a5a-97fa-0ba5622dec5e\",\"code\":\"DataInspectionFailed\",\"message\":\"Input text data may contain inappropriate content.\"}"

func TestPolicyRefusalReadsAnSSEFrame(t *testing.T) {
	note, ok := policyRefusal([]byte(bailianRefusedFrame))
	if !ok {
		t.Fatal("policyRefusal: a 400 whose body is an event:error frame was not read as a refusal (#11736)")
	}
	t.Log(note)
	if _, ok := policyRefusal([]byte("data: {\"code\":\"DataInspectionFailed\",\"message\":\"Input text data may contain inappropriate content.\"}")); !ok {
		t.Fatal("policyRefusal: a data line alone was not read as a refusal")
	}
	if _, ok := policyRefusal([]byte("event: ping\ndata: {\"type\":\"ping\"}")); ok {
		t.Fatal("policyRefusal: a ping frame was read as a refusal")
	}
}
