package gateway

import (
	"testing"
	"time"
)

// What a test starts ends with it (#11444): a page's watch outlived its
// test, read artifact.Dir on each of its looks, and ran into the next
// test's cleanup putting artifact.Dir back — a race the later test was
// named in. endPageWork ends each page's watch and waits for the goroutine
// to have returned before the test's folder is put back.
func TestPageWorkEndsEachPagesWatch(t *testing.T) {
	id, bridge, leave := deskKept(t, time.Hour)
	time.Sleep(100 * time.Millisecond)
	waitKept(t, bridge, deskAll, "a tab has the page open")
	st := desktopStateOf(id, nil)
	st.mu.Lock()
	watched, done := st.watched, st.watchDone
	st.mu.Unlock()
	if !watched {
		t.Fatalf("a page with a key, a tray icon and the Dock is not looked at")
	}

	endPageWork(t)
	leave()

	st.mu.Lock()
	defer st.mu.Unlock()
	// watchDone was cleared in the watch's last act under the lock, after
	// it stopped: nil here is the goroutine having gone, which the wait in
	// endPageWork covered
	if st.watched || st.watchDone != nil || done == nil {
		t.Errorf("endPageWork left the page's watch going (watched=%v done-nil=%v): it reads artifact.Dir as the next test's cleanup puts it back",
			st.watched, st.watchDone == nil)
	}
	if st.onDock() || st.tray || len(st.shortcuts) > 0 {
		t.Errorf("endPageWork left the page's work on the computer: %q (key=%d tray=%v)",
			bridge.kept(), len(st.shortcuts), st.tray)
	}
}
