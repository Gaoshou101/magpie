package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// #9770: a SHA-256 GitHub repository's tree entries name blobs with 64
// hex digits, but fetchBlob hashed with SHA-1 only, so every file failed
// with "changed while it was being fetched". A fake repository whose file
// list is SHA-256 must install its skills.
func TestSkillsFromASHA256Repository(t *testing.T) {
	sandbox(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")

	files := map[string]string{
		"skills/docs/SKILL.md":       "---\nname: docs\ndescription: Docs\n---\n# Docs\n",
		"skills/docs/guide.md":       "# Guide\n",
		"skills/docs/scripts/run.sh": "#!/bin/sh\necho run\n",
		// the app's own, past the test's size limit: the whole download
		// gives up and the skills' folders are fetched alone
		"app/app.bin": strings.Repeat("x", 240<<10),
	}
	sha256Of := func(body string) string {
		h := sha256.New()
		fmt.Fprintf(h, "blob %d\x00%s", len(body), body)
		return hex.EncodeToString(h.Sum(nil))
	}

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := strings.Cut(r.URL.Path, "/git/trees/"); !ok {
			http.NotFound(w, r)
			return
		}
		var tree []map[string]any
		dirs := map[string]bool{"skills": true, "skills/docs": true}
		paths := []string{}
		for p := range files {
			if !strings.HasPrefix(p, "skills/") {
				continue // the app's own, not in the skills' tree
			}
			paths = append(paths, p)
		}
		for d := range dirs {
			paths = append(paths, d)
		}
		sort.Strings(paths)
		for _, p := range paths {
			at := p
			if dirs[p] {
				tree = append(tree, map[string]any{"mode": "040000", "path": at, "sha": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "type": "tree"})
				continue
			}
			mode := "100644"
			if strings.HasSuffix(p, ".sh") {
				mode = "100755"
			}
			tree = append(tree, map[string]any{"mode": mode, "path": at, "sha": sha256Of(files[p]), "size": len(files[p]), "type": "blob"})
		}
		w.Write([]byte(`{"sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","truncated":false,"tree":[`))
		for i, e := range tree {
			if i > 0 {
				w.Write([]byte(","))
			}
			b, _ := json.Marshal(e)
			w.Write(b)
		}
		w.Write([]byte(`]}`))
	}))
	defer api.Close()

	serve := map[string]string{}
	raw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := strings.CutPrefix(r.URL.Path, "/o/r/HEAD/")
		body, ok := serve[p]
		if !ok {
			if body, ok = files[p]; !ok {
				http.NotFound(w, r)
				return
			}
		}
		fmt.Fprint(w, body)
	}))
	defer raw.Close()

	codeload := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(tarball(t, files))
	}))
	defer codeload.Close()

	oldT, oldA, oldR, oldM := tarballURL, githubAPI, rawURL, maxFetch
	tarballURL = func(repo, ref string) string { return codeload.URL + "/tar/" + repo }
	maxFetch = 100 << 10
	githubAPI = api.URL
	rawURL = func(repo, ref, path string) string {
		if ref == "" {
			ref = "HEAD"
		}
		return raw.URL + "/" + repo + "/" + ref + "/" + path
	}
	t.Cleanup(func() { tarballURL, githubAPI, rawURL, maxFetch = oldT, oldA, oldR, oldM })

	forgetProbes()
	p, err := ProbeSkills("https://github.com/o/r")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	var names []string
	for _, c := range p.Candidates {
		names = append(names, c.Path)
	}
	if len(names) != 1 || names[0] != "skills/docs" {
		t.Fatalf("candidates %v, want [skills/docs]", names)
	}
	// what raw hands out must still be the file the tree names, in the
	// SHA-256 format too: one that isn't fails its check as before
	serve["skills/docs/guide.md"] = "something else"
	if _, err := ProbeSkills("https://github.com/o/r"); err == nil || !strings.Contains(err.Error(), "changed while it was being fetched") {
		t.Fatalf("a file that isn't the listed one: %v", err)
	}
	delete(serve, "skills/docs/guide.md")
	forgetProbes()

	ok(t)(InstallSkills("https://github.com/o/r", []string{"skills/docs"}, []string{"claude"}))
	for _, f := range []string{"docs/SKILL.md", "docs/guide.md", "docs/scripts/run.sh"} {
		b, err := os.ReadFile(filepath.Join(skillDir("."), f))
		if err != nil || string(b) != files["skills/"+f] {
			t.Errorf("%s: %q, %v", f, b, err)
		}
	}
}
