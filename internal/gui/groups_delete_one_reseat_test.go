package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// #8913: deleting one routing group through its own delete action moves
// the agents set on it, as the batch delete (ids) does; the editor's
// Remove deletes one group at a time, and an agent left on group/<id>
// asks next for a model magpie no longer serves.
func TestGroupDeleteOneMovesAgents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("PATH", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "a", Name: "A", Chat: "http://127.0.0.1:1/v1", Key: "ka", Models: []string{"m"}},
		{ID: "b", Name: "B", Chat: "http://127.0.0.1:1/v1", Key: "kb", Models: []string{"m"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "Mine", Members: []string{"a/m", "b/m"}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	c, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Apply("model", "group/mine"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/delete", strings.NewReader(`{"id":"mine"}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var st groupsJSON
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	want := agent.Move{Agent: "Claude Code", Field: "model", From: "group/mine"}
	if len(st.Moved) != 1 || st.Moved[0].Agent != want.Agent || st.Moved[0].Field != want.Field || st.Moved[0].From != want.From {
		t.Fatalf("moved: %+v", st.Moved)
	}
	if got := c.Field("model").Get(); got == "group/mine" {
		t.Fatalf("claude still on the deleted group: %q", got)
	}
}
