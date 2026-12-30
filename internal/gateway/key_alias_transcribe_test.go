package gateway

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// A gateway key's model aliases are resolved before any route reads the
// model (identifyCaller -> aliasRequest), but a multipart body is no JSON,
// so the speech-to-text routes saw the name unresolved (#11748): chat and
// speech answered 200 for a key's name, transcriptions and translations
// said magpie knows no such model. The route reads the form's model part,
// so it resolves it through the caller key's aliases there, and the form
// the vendor is sent carries the real id, as it does for a real id named.
func TestTranscriptionResolvesAKeysModelAlias(t *testing.T) {
	s, sc := scribed(t)
	keys, secrets := newCaller(t, "Named")
	if _, err := access.Update("aliases-key", access.Change{Key: keys[0].ID, Aliases: map[string]string{"foo-stt": "ears/whisper-1"}}); err != nil {
		t.Fatal(err)
	}
	body, ctype := audioFormBody(t, "model", "foo-stt")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", bytes.NewReader(body))
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Authorization", "Bearer "+secrets[0])
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("by name: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"text":"Hello from the magpie."`) {
		t.Fatalf("no transcript: %s", rec.Body.String())
	}
	sent, types := sc.got("/v1/audio/transcriptions")
	if len(sent) != 1 {
		t.Fatalf("vendor was sent %d bodies", len(sent))
	}
	vals, _ := formOf(t, types[0], sent[0])
	if vals["model"] != "whisper-1" {
		t.Fatalf("vendor was asked for %q, not the real id", vals["model"])
	}
}

// A key's name is one key's affair: another key's request by it is
// refused, and the real id is everybody's, named or not.
func TestTranscriptionAliasStaysWithItsKey(t *testing.T) {
	s, _ := scribed(t)
	_, secrets := newCaller(t, "Named", "Plain")
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("aliases-key", access.Change{Key: keys[len(keys)-2].ID, Aliases: map[string]string{"foo-stt": "ears/whisper-1"}}); err != nil {
		t.Fatal(err)
	}
	body, ctype := audioFormBody(t, "model", "foo-stt")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", bytes.NewReader(body))
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Authorization", "Bearer "+secrets[1])
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatalf("another key reached the name: %d %s", rec.Code, rec.Body.String())
	}
	realBody, realCtype := audioFormBody(t, "model", "ears/whisper-1")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/v1/audio/transcriptions", bytes.NewReader(realBody))
	req.Header.Set("Content-Type", realCtype)
	req.Header.Set("Authorization", "Bearer "+secrets[1])
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("real id: %d %s", rec.Code, rec.Body.String())
	}
}
