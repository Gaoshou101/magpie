package gateway

import (
	"testing"
)

// A title turn offers the model no tool, so one that wants a tool writes
// its call into the text, and DeepSeek's DSML wrapper has nothing that
// runs it (#10148, STUPIDDDD0): its first line, "<｜｜DSML｜｜ calls>", is
// markup, not the answer, and must never become the thread's title.
func TestTitleJSONNeverTakesACallWrittenAsText(t *testing.T) {
	dsml := "<｜｜DSML｜｜ calls>\n" +
		"<｜｜DSML｜｜ invoke name=\"exec_command\">\n" +
		"<｜｜DSML｜｜ parameter name=\"cmd\" string=\"true\">ls</｜｜DSML｜｜ parameter>\n" +
		"</｜｜DSML｜｜ invoke>\n" +
		"</｜｜DSML｜｜ calls>"
	for _, in := range []string{
		dsml,
		// first thing in a code fence, as the model writes a call
		"```\n" + dsml + "\n```",
		// the plain marks, and a bare invoke
		"<tool_call>{\"name\":\"exec_command\"}</tool_call>",
		"<invoke name=\"exec_command\"><parameter name=\"cmd\">ls</parameter></invoke>",
	} {
		if got := titleJSON(in, titleShape{}); got != "" {
			t.Errorf("a call written as text became the title: %q from %q", got, in)
		}
	}
	// the model's own words before its call are the title
	if got := titleJSON("Fix the login redirect\n"+dsml, titleShape{}); got != `{"title":"Fix the login redirect"}` {
		t.Errorf("the words before the call: %q", got)
	}
	// a JSON answer whose own fields name such a tag keeps both: the
	// markup is the model's prose about it, not a call to cut (#10148)
	said := `{"title":"Update gateway docs","description":"Document <tool_call> syntax"}`
	if got := titleJSON(said, titleShape{}); got != `{"title":"Update gateway docs"}` {
		t.Errorf("a JSON answer with a literal tag: %q", got)
	}
	body0 := `{"text":{"format":{"type":"json_schema","strict":true,"schema":{"type":"object","properties":{"title":{"type":"string","maxLength":36},"description":{"type":"string"}},"required":["title","description"],"additionalProperties":false}}}}`
	if got := titleJSON(said, titleShapeOf([]byte(body0))); got != "{\"description\":\"Document \\u003ctool_call\\u003e syntax\",\"title\":\"Update gateway docs\"}" {
		t.Errorf("a JSON answer's own description: %q", got)
	}
	// a schema's other fields are filled from that title, not the markup
	body := `{"text":{"format":{"type":"json_schema","strict":true,"schema":{"type":"object","properties":{"title":{"type":"string","maxLength":36},"description":{"type":"string"}},"required":["title","description"],"additionalProperties":false}}}}`
	if got := titleJSON("Fix the login redirect\n"+dsml, titleShapeOf([]byte(body))); got != `{"description":"Fix the login redirect","title":"Fix the login redirect"}` {
		t.Errorf("the schema's fields: %q", got)
	}
}
