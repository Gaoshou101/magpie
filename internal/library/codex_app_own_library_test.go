package library

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The Codex app on macOS is ChatGPT.app (com.openai.codex): its cua_repl
// runs from inside it, its command the app's own executable and not the
// node_repl runtime under cua_node. A server its app writes into
// config.toml itself is Codex's own (#10567).
func TestFoundServersCodexChatGPTAppOwn(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".codex/config.toml"), `[mcp_servers.cua_repl]
command = "/Applications/ChatGPT.app/Contents/MacOS/ChatGPT"
enabled = false

[mcp_servers.mine]
command = "/opt/tools/mine"
`)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]bool{}
	for _, f := range v.FoundServers {
		own[f.Server.Name] = f.Own
	}
	if want := map[string]bool{"cua_repl": true, "mine": false}; !maps.Equal(own, want) {
		t.Errorf("own: %v, want %v", own, want)
	}
}

// A server the Codex app writes into its config itself, in the library
// from before it was told apart, is taken out of the library and out of
// what the library last wrote into Codex, and a sync writes none of it
// back into Codex's config (#10567). A server also given to another
// agent stays there.
func TestLibraryDropsCodexAppOwnServer(t *testing.T) {
	h := sandbox(t)
	l := &Library{
		MCP: []*Server{
			{Name: "cua_repl", Transport: "stdio", Command: "/Applications/ChatGPT.app/Contents/MacOS/ChatGPT", Agents: []string{"codex", "claude"}},
			{Name: "gh", Transport: "stdio", Command: "gh-mcp", Agents: []string{"codex"}},
		},
		Applied: map[string]*Applied{
			"codex":  {MCP: []string{"cua_repl", "gh"}},
			"claude": {MCP: []string{"cua_repl"}},
		},
	}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(h, ".codex/config.toml")
	write(t, cfg, "model = \"gpt-5.5\"\n")
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	got, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := got.server("cua_repl")
	if s == nil {
		t.Fatalf("cua_repl gone from the library, though Claude is given it:\n%s", mustJSON(t, got.MCP))
	}
	if slices.Contains(s.Agents, "codex") || !slices.Contains(s.Agents, "claude") {
		t.Errorf("cua_repl agents: %v, want claude alone", s.Agents)
	}
	if a := got.Applied["codex"]; a != nil && slices.Contains(a.MCP, "cua_repl") {
		t.Errorf("codex's applied still lists cua_repl: %v", a.MCP)
	}
	if text := read(t, cfg); strings.Contains(text, "cua_repl") {
		t.Errorf("cua_repl written back into Codex's config:\n%s", text)
	}
	if !strings.Contains(read(t, cfg), "gh-mcp") {
		t.Errorf("gh not given to Codex:\n%s", read(t, cfg))
	}
}

// One given to no other agent goes from the library too.
func TestLibraryDropsCodexAppOwnServerAlone(t *testing.T) {
	h := sandbox(t)
	l := &Library{
		MCP:     []*Server{{Name: "cua_repl", Transport: "stdio", Command: "/Applications/ChatGPT.app/Contents/MacOS/ChatGPT", Agents: []string{"codex"}}},
		Applied: map[string]*Applied{"codex": {MCP: []string{"cua_repl"}}},
	}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(h, ".codex/config.toml"), "model = \"gpt-5.5\"\n")
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if raw := read(t, path()); strings.Contains(raw, "cua_repl") {
		t.Errorf("library.json still holds cua_repl:\n%s", raw)
	}
	if text := read(t, filepath.Join(h, ".codex/config.toml")); strings.Contains(text, "cua_repl") {
		t.Errorf("cua_repl written into Codex's config:\n%s", text)
	}
}
