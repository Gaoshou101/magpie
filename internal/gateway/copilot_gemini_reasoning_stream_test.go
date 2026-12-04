package gateway

import "testing"

// #8911: Copilot's Gemini models stream their thoughts as
// delta.reasoning_text (2aea68921b added it everywhere but streamEvent).
// Taken for content, a turn that only thought and then ended
// finish_reason:"error" leaked to the agent with a 200 — holdWriter's
// spoke stood true, the refusal handover passed nothing, and the group
// never failed over to its next member.
func TestStreamEventCopilotGeminiReasoningTextError(t *testing.T) {
	chunk := `data: {"choices":[{"index":0,"delta":{"reasoning_text":"hmm"}}]}`
	if k, _, _ := streamEvent([]byte(chunk)); k != eventThinking {
		t.Errorf("reasoning_text chunk = %d, want %d (eventThinking)", k, eventThinking)
	}
	end := `data: {"choices":[{"index":0,"delta":{"reasoning_text":"hmm"},"finish_reason":"error"}]}`
	if k, _, msg := streamEvent([]byte(end)); k != eventError || msg != finishFailed {
		t.Errorf("reasoning-only error end = %d %q, want %d %q", k, msg, eventError, finishFailed)
	}
	for _, ev := range []string{
		`data: {"choices":[{"index":0,"delta":{"reasoning_opaque":"o"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"reasoning_details":[{"type":"reasoning.text","text":"hmm"}]}}]}`,
	} {
		if k, _, _ := streamEvent([]byte(ev)); k != eventThinking {
			t.Errorf("%s = %d, want %d (eventThinking)", ev, k, eventThinking)
		}
	}
	// content still says itself
	if k, _, _ := streamEvent([]byte(`data: {"choices":[{"index":0,"delta":{"content":"hi"}}]}`)); k != eventContent {
		t.Errorf("content = %d, want %d (eventContent)", k, eventContent)
	}
}
