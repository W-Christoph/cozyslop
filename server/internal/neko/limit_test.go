package neko_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cozycast/internal/neko"
)

// A program in neko's place must not fill the server's memory.
func TestAnswersAreLimited(t *testing.T) {
	size := 1 << 20
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"id":"`+strings.Repeat("a", size)+`"}]`)
	}))
	defer srv.Close()
	c, err := neko.NewClient(srv.URL, "admin-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := c.ListMembers(context.Background()); err != nil || len(m) != 1 {
		t.Errorf("1 MB: %d members, %v", len(m), err)
	}
	size = 5 << 20
	if _, err := c.ListMembers(context.Background()); err == nil {
		t.Error("an answer of 5 MB was taken")
	}
}
