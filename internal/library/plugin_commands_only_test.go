package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A plugin whose only parts are slash commands (#9206, dawn1095): parts()
// counts commands, so the install goes on past the "no parts" check, but
// the empty check before registering left them out, so such a plugin was
// taken as all-clashing and skipped[len(skipped)-1] panicked (index out of
// range [-1]) with nothing skipped, crash-looping the app and, on the CLI,
// every later `library plugin update` of it.
func TestCommandsOnlyPluginInstalls(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "code-review")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"code-review","version":"1.0.0"}`)
	write(t, filepath.Join(src, "commands/review.md"), "Review the change.\n")

	p, err := ProbePlugins(src)
	if err != nil || len(p.Candidates) != 1 {
		t.Fatalf("probe: %v %+v", err, p)
	}
	if c := p.Candidates[0]; c.Name != "code-review" || c.Commands != 1 {
		t.Fatalf("candidate: %+v", c)
	}

	res := ok(t)(InstallPlugins(src, nil, []string{"claude"}))
	if len(res.Installed) != 1 || res.Installed[0] != "code-review" {
		t.Fatalf("installed: %+v", res.Installed)
	}
	if _, err := os.Stat(filepath.Join(Dir(), "plugins", "code-review")); err != nil {
		t.Fatalf("the plugin's files are gone after install: %v", err)
	}
	if got := read(t, filepath.Join(h, ".claude", "commands", "code-review", "review.md")); !strings.Contains(got, "Review the change.") {
		t.Errorf("claude lacks the plugin's command: %q", got)
	}
}
