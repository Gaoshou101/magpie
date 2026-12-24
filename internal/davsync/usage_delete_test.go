package davsync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// An old day file the server refuses to take away (an S3 policy without
// s3:DeleteObject, a WebDAV server that refuses DELETE): the refusal is
// said on the usage line, and the rest of usage is shared all the same
// (#11309). A day not there (404) is not a refusal.

// refuseS3Deletes wraps a fakeS3 to refuse every DELETE with 403.
type refuseS3Deletes struct {
	*fakeS3
	refusals int
}

func (f *refuseS3Deletes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		f.mu.Lock()
		f.refusals++
		f.mu.Unlock()
		f.fail(w, http.StatusForbidden, "AccessDenied")
		return
	}
	f.fakeS3.ServeHTTP(w, r)
}

// The same as TestUsageSharedThroughS3's list answer, so that the fake
// keeps serving the listing while its DELETEs are refused.
func (f *refuseS3Deletes) answerList(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.signed(r, nil) {
		f.fail(w, http.StatusForbidden, "SignatureDoesNotMatch")
		return
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult>`)
	prefix := r.URL.Query().Get("prefix")
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			fmt.Fprintf(&b, `<Contents><Key>%s</Key><ETag>%s</ETag></Contents>`, k, f.etags[k])
		}
	}
	b.WriteString(`<IsTruncated>false</IsTruncated></ListBucketResult>`)
	w.Write([]byte(b.String()))
}

func TestUsageSharedWhenS3RefusesDelete(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	f, srv := newFakeS3(t)
	rf := &refuseS3Deletes{fakeS3: f}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" && key == "":
			rf.answerList(w, r)
		default:
			rf.ServeHTTP(w, r)
		}
	})
	ctx := context.Background()
	cfg := f.config(srv)
	cfg.Usage = true
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(time.Now().Add(-time.Minute), "deepseek-chat", 100))
	if err := SyncNow(ctx); err != nil {
		t.Fatalf("a: %v", err)
	}
	aID, _ := usage.Computer()
	// an old day of this computer's, past the window: its owner takes it
	// away, but the server refuses — and a call of today, so that the
	// refusal round also has new days to put up
	old2 := "team x+y/magpie/usage/" + aID + "-2020-01-01" + usageExt
	f.mu.Lock()
	f.store(old2, []byte("old"))
	f.mu.Unlock()
	usage.Append(call(time.Now().Add(-time.Minute), "deepseek-chat", 300))

	if err := SyncNow(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	st := Status()
	if st.UsageError == "" {
		t.Fatal("the refusal is not said on the usage line")
	}
	if !strings.Contains(st.UsageError, "removing") && !strings.Contains(st.UsageError, "delete") {
		t.Fatalf("usage line says nothing of a removal: %q", st.UsageError)
	}
	f.mu.Lock()
	_, still := f.objects[old2]
	f.mu.Unlock()
	if !still {
		t.Fatal("the old day is gone though the server refused the DELETE")
	}
	// the new day went up in the same round the DELETE was refused
	if p := usage.QueryPage(usage.All, usage.Filter{}, 0, 100); p.Total != 2 || p.Sum.Input != 400 {
		t.Fatalf("%d rows, %d in: the refusal held the new days back", p.Total, p.Sum.Input)
	}
	f.mu.Lock()
	var newest string
	for k := range f.objects {
		if strings.HasPrefix(k, "team x+y/magpie/usage/"+aID+"-") && k != old2 && k > newest {
			newest = k
		}
	}
	up := len(f.objects[newest])
	f.mu.Unlock()
	if up == 0 {
		t.Fatal("no new day file went up in the refusal round")
	}
}

// A refusal of a read or a write still fails the share, as before.
func TestUsageRefusedDeleteDoesNotMaskOtherErrors(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	f, srv := newFakeS3(t)
	rf := &refuseS3Deletes{fakeS3: f}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" && key == "":
			rf.answerList(w, r)
		default:
			rf.ServeHTTP(w, r)
		}
	})
	ctx := context.Background()
	cfg := f.config(srv)
	cfg.Usage = true
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(time.Now().Add(-time.Minute), "deepseek-chat", 100))
	if err := SyncNow(ctx); err != nil {
		t.Fatalf("a: %v", err)
	}
	aID, _ := usage.Computer()
	old2 := "team x+y/magpie/usage/" + aID + "-2020-01-01" + usageExt
	f.mu.Lock()
	f.store(old2, []byte("old"))
	f.mu.Unlock()
	// a second refusal: the line says it once, not once per file
	older := "team x+y/magpie/usage/" + aID + "-2019-06-01" + usageExt
	f.mu.Lock()
	f.store(older, []byte("older"))
	f.mu.Unlock()

	if err := SyncNow(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	msg := Status().UsageError
	if msg == "" {
		t.Fatal("the refusal is not said on the usage line")
	}
	// one aggregated sentence, not one per refused file
	if strings.Count(msg, "HTTP 403") != 1 || !strings.Contains(msg, "and 1 more") {
		t.Fatalf("the usage line does not say the refusals once: %q", msg)
	}
}

// A day the server says is not there (404) is done, not a refusal.
func TestUsageS3DeleteNotFoundIsNoError(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	f, srv := newFakeS3(t)
	ctx := context.Background()
	cfg := f.config(srv)
	cfg.Usage = true
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(time.Now().Add(-time.Minute), "deepseek-chat", 100))
	if err := SyncNow(ctx); err != nil || Status().UsageError != "" {
		t.Fatalf("a: %v %q", err, Status().UsageError)
	}
	// the listing names a day its DELETE answers 404 for: another computer
	// took it away in between
	aID, _ := usage.Computer()
	ghost := "team x+y/magpie/usage/" + aID + "-2020-01-01" + usageExt
	ghostKey := ghost
	notFounds := 0
	base := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if r.Method == http.MethodDelete && key == ghostKey {
			notFounds++
			w.WriteHeader(http.StatusNotFound)
			return
		}
		base.ServeHTTP(w, r)
	})
	f.mu.Lock()
	f.store(ghost, []byte("ghost"))
	f.mu.Unlock()
	if err := SyncNow(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if notFounds != 1 {
		t.Fatalf("%d DELETEs answered 404, not the one for the day the listing named", notFounds)
	}
	if msg := Status().UsageError; msg != "" {
		t.Fatalf("a 404 on DELETE is an error: %q", msg)
	}
}

// The same on a WebDAV server that refuses DELETE: the refusal is said
// on the usage line, and the rest of usage is shared all the same.
func TestUsageSharedWhenWebDAVRefusesDelete(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}, refuseDeletes: true}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true, Usage: true}
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(time.Now().Add(-time.Minute), "deepseek-chat", 100))
	if err := Now(ctx); err != nil {
		t.Fatalf("a: %v", err)
	}
	aID, _ := usage.Computer()
	old2 := "/dav/magpie/usage/" + aID + "-2020-01-01" + usageExt
	fake.mu.Lock()
	fake.files[old2] = []byte("old")
	fake.mu.Unlock()
	usage.Append(call(time.Now().Add(-time.Minute), "deepseek-chat", 300))

	if err := Now(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	st := Status()
	if st.UsageError == "" {
		t.Fatal("the refusal is not said on the usage line")
	}
	if !strings.Contains(st.UsageError, "WebDAV server") {
		t.Fatalf("usage line says nothing of the server's refusal: %q", st.UsageError)
	}
	fake.mu.Lock()
	_, still := fake.files[old2]
	fake.mu.Unlock()
	if !still {
		t.Fatal("the old day is gone though the server refused the DELETE")
	}
	// the new day went up in the same round the DELETE was refused
	if p := usage.QueryPage(usage.All, usage.Filter{}, 0, 100); p.Total != 2 || p.Sum.Input != 400 {
		t.Fatalf("%d rows, %d in: the refusal held the new days back", p.Total, p.Sum.Input)
	}
	fake.mu.Lock()
	n := 0
	for p := range fake.files {
		if strings.HasPrefix(p, "/dav/magpie/usage/"+aID+"-") && p != old2 {
			n++
		}
	}
	fake.mu.Unlock()
	if n == 0 {
		t.Fatal("no new day file went up despite the refusal")
	}
}
