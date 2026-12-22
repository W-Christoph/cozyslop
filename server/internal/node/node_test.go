package node

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Without a scheme the agent speaks HTTPS only: blocking HTTPS must not get
// it to pair over plain HTTP.
func TestNoFallbackToPlainHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("asked over plain HTTP: %s %s", r.Method, r.URL)
		http.Error(w, "{}", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := Run(ctx, Config{Hub: host, Name: "home", StateDir: t.TempDir(), Out: &out, RetryEvery: 5 * time.Millisecond}); err == nil {
		t.Fatal("paired")
	}
	if n := strings.Count(out.String(), "give its address as http://"+host); n != 1 {
		t.Errorf("the hint came %d times:\n%s", n, &out)
	}
}

func TestHubURL(t *testing.T) {
	for in, want := range map[string]string{
		"cozy.example.com":     "https://cozy.example.com",
		" cozy.example.com/ ":  "https://cozy.example.com",
		"http://203.0.113.10/": "http://203.0.113.10",
		"https://a.example":    "https://a.example",
	} {
		if got := hubURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
