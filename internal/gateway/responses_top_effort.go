package gateway

import (
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Some Responses clients name their effort the way Chat Completions does,
// at the top (reasoning_effort): ZCode's openai-responses did, and a
// provider serving Responses natively turned the whole request away over
// the field it doesn't know — the Responses API names it in reasoning
// (#12129, upstream "reasoning_effort: requires a native Responses
// target"). effortAsReasoning moves a top-level effort into
// reasoning.effort on a Responses request, which every reader and every
// upstream of the API reads: the field goes as reasoning, and reasoning's
// other members (the summary a Codex client asks) stay as they were. A
// request that already names its effort in reasoning keeps that one and
// loses the top-level say: a body naming two would leave which one counts
// to the upstream. Any other protocol, and a request with no such field,
// go as they came.
func effortAsReasoning(proto provider.Protocol, body []byte) []byte {
	if proto != provider.Responses || !bodyHas(body, `"reasoning_effort"`) {
		return body
	}
	var v struct {
		ReasoningEffort string           `json:"reasoning_effort"`
		Reasoning       *json.RawMessage `json:"reasoning"`
	}
	if decodeJSON(body, &v) != nil {
		return body
	}
	effort := strings.TrimSpace(v.ReasoningEffort)
	if effort == "" {
		if v.Reasoning != nil {
			return body // nothing to move; reasoning stands as it came
		}
		// a field naming no level is no ask, and a native Responses
		// upstream turns the empty field away as an unknown argument
		// like any other: only it goes
		if out, ok := tidyBody(body, &tidyTop{drop: []string{"reasoning_effort"}}, true); ok {
			return out
		}
		return body
	}
	members := map[string]json.RawMessage{}
	if v.Reasoning != nil {
		if json.Unmarshal(*v.Reasoning, &members) != nil || members == nil {
			members = map[string]json.RawMessage{}
		}
	}
	if _, has := members["effort"]; !has && effort != "" {
		members["effort"], _ = json.Marshal(effort)
	}
	reasoning, err := json.Marshal(members)
	if err != nil {
		return body
	}
	top := &tidyTop{drop: []string{"reasoning_effort"}}
	top.put("reasoning", reasoning)
	out, ok := tidyBody(body, top, true)
	if !ok {
		return body
	}
	return out
}
