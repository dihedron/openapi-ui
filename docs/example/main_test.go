package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// the program of the guide does what the guide says
func TestExample(t *testing.T) {
	routes := routes()
	for _, c := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{"GET", "/api/notes", "", http.StatusOK, "[]"},
		{"POST", "/api/notes", `{"text":""}`, http.StatusBadRequest, "not a note"},
		{"POST", "/api/notes", `{"text":"Water"}`, http.StatusCreated, ""},
		{"GET", "/api/notes", "", http.StatusOK, `[{"text":"Water"}]`},
		{"GET", "/api-ui/", "", http.StatusOK, "<title>Notes"},
		{"GET", "/api-ui/openapi-ui.js", "", http.StatusOK, "Code generated"},
	} {
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
		if ui := strings.HasPrefix(c.path, "/api-ui/"); ui != (w.Header().Get("Content-Security-Policy") == policy) {
			t.Errorf("%s: the policy is %q", c.path, w.Header().Get("Content-Security-Policy"))
		}
	}
}

// nginx.conf in the guide sends the same policy as the program
func TestNginxPolicy(t *testing.T) {
	conf, err := os.ReadFile("../files/nginx.conf")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), policy) {
		t.Error("nginx.conf has another policy")
	}
}
