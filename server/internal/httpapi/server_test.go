package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestReadJSONRequiresEndOfBody(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
	}{
		{"object", `{"name":"alice"}`, 200},
		{"whitespace", "{\"name\":\"alice\"} \n\t", 200},
		{"second object", `{"name":"alice"}{}`, 400},
		{"null", `{"name":"alice"} null`, 400},
		{"array", `{"name":"alice"} []`, 400},
		{"junk", `{"name":"alice"} junk`, 400},
		{"unfinished", `{"name":"alice"} {`, 400},
		{"unknown field", `{"unknown":true}`, 400},
		{"empty", "", 400},
		{"oversized object", `{"name":"` + strings.Repeat("a", maxJSONBody) + `"}`, 413},
		{"oversized trailing whitespace", `{}` + strings.Repeat(" ", maxJSONBody), 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			w := httptest.NewRecorder()
			var out struct{ Name string }
			if got := readJSON(w, r, &out); got != (tt.status == 200) || w.Code != tt.status {
				t.Fatalf("readJSON=%v status=%d body=%s", got, w.Code, w.Body)
			}
			if tt.status >= 400 {
				var failure struct{ Error string }
				if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || failure.Error == "" {
					t.Fatalf("missing JSON error: %s (%v)", w.Body, err)
				}
			}
		})
	}
}

func TestPageHeaders(t *testing.T) {
	handler := New(Deps{Web: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html></html>")}}}).Handler()
	for _, path := range []string{"/", "/room/default", "/login"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		policy := res.Header().Get("Content-Security-Policy")
		if res.Code != 200 || res.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(policy, "default-src 'self'") || !strings.Contains(policy, "frame-ancestors 'none'") {
			t.Errorf("%s: %d %v", path, res.Code, res.Header())
		}
	}
}

// After an update the page is the new one, and only new scripts are loaded.
func TestPageCaching(t *testing.T) {
	file := &fstest.MapFile{Data: []byte("x")}
	handler := New(Deps{Web: fstest.MapFS{"index.html": file, "assets/index-abc.js": file, "png/favicon.png": file}}).Handler()
	for path, want := range map[string]string{
		"/":                    "no-cache",
		"/room/default":        "no-cache",
		"/assets/index-old.js": "no-cache", // gone: the page instead
		"/assets/index-abc.js": "public, max-age=31536000, immutable",
		"/png/favicon.png":     "",
		"/reset/token":         "no-store",
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		if got := res.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control %q, want %q", path, got, want)
		}
	}
}
