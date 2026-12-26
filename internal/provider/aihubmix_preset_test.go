package provider

import "testing"

// #11316: AiHubMix's preset speaks its Responses API beside Chat and
// Anthropic's Messages, so a Responses client is asked there natively, not
// translated: aihubmix.com/v1/responses answers (the reporter set it by
// hand and a provider test passed on all three).
func TestAiHubMixPresetResponses(t *testing.T) {
	pr := Preset("aihubmix")
	if pr == nil {
		t.Fatal("no preset aihubmix")
	}
	if pr.Responses != "https://aihubmix.com/v1" {
		t.Errorf("preset Responses = %q, want https://aihubmix.com/v1", pr.Responses)
	}
	if pr.Chat != "https://aihubmix.com/v1" {
		t.Errorf("preset Chat = %q, want https://aihubmix.com/v1", pr.Chat)
	}
	if pr.Anthropic != "https://aihubmix.com" {
		t.Errorf("preset Anthropic = %q, want https://aihubmix.com", pr.Anthropic)
	}
}
