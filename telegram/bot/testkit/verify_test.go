package testkit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyReportsInvalidUnexpectedAndUnconsumed(t *testing.T) {
	f := newFixture()
	defer f.server.Close()
	f.Expect("getMe", Reply(http.StatusOK, "{}"))
	f.Expect("sendMessage", nil)
	f.Expect("bad/path")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/bot"+token+"/sendPhoto", strings.NewReader("{}"))
	w := httptest.NewRecorder()
	f.serve(w, req)
	if w.Code != http.StatusBadRequest || len(f.Calls()) != 1 {
		t.Fatal(w.Code, f.Calls())
	}
	w = httptest.NewRecorder()
	f.serve(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/other", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatal(w.Code)
	}
	err := f.Verify()
	for _, s := range []string{"getMe has 1 unconsumed responses", "nil response", "invalid script", "unexpected sendPhoto", "invalid Bot API request"} {
		if err == nil || !strings.Contains(err.Error(), s) {
			t.Fatalf("missing %q in %v", s, err)
		}
	}
}
