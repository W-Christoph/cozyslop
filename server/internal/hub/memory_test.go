package hub

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"cozycast/internal/diag"
	"cozycast/internal/store"
)

func TestRoomMemory(t *testing.T) {
	var mu sync.Mutex
	answer, status := `{"used": 2147483648, "limit": 3355443200, "oomKills": 1}`, http.StatusOK
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer desktop.Close()
	set := func(a string, s int) { mu.Lock(); answer, status = a, s; mu.Unlock() }

	f := newFixture(t, store.RoomSettings{})
	f.r.memoryURL = desktop.URL
	f.h.Locks() // RoomMemory reads the rooms Locks saw
	if _, ok := f.h.RoomMemory(); ok {
		t.Fatal("memory before any answer")
	}

	// The first answer is the baseline: programs ended before are not news.
	last := f.r.checkMemory(f.ctx, nil)
	m, ok := f.h.RoomMemory()
	if !ok || m.Used != 2<<30 || m.Limit != 3200<<20 || last.OOMKills != 1 {
		t.Fatalf("memory %+v, ok %v, last %+v", m, ok, last)
	}

	set(`{"used": 3355443200, "limit": null, "oomKills": 3}`, http.StatusOK)
	if last = f.r.checkMemory(f.ctx, last); last.OOMKills != 3 {
		t.Fatalf("last %+v", last)
	}
	if m, _ := f.h.RoomMemory(); m.Limit != 0 {
		t.Fatalf("no cap: limit %d", m.Limit)
	}
	set("", http.StatusNotFound)
	if again := f.r.checkMemory(f.ctx, last); again != last {
		t.Fatalf("no answer: %+v", again)
	}
	if _, ok := f.h.RoomMemory(); ok {
		t.Fatal("memory without an answer")
	}
}

// What is noted between two answers of a room.
func TestRoomMemoryNotes(t *testing.T) {
	report := func(kills, browser, unloaded, urgent int) string {
		return fmt.Sprintf(`{"used": 1048576, "limit": 2097152, "oomKills": %d, "swap": 3145728, "swapLimit": 4194304, "stalled": 12.7,
			"browser": %d, "tabs": {"loaded": 5, "unloaded": %d, "urgent": %d}}`, kills, browser, unloaded, urgent)
	}
	var answer string
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(answer)) }))
	defer desktop.Close()
	f := newFixture(t, store.RoomSettings{})
	f.r.memoryURL = desktop.URL
	var out strings.Builder
	f.r.log = slog.New(diag.NewHandler(slog.NewTextHandler(&out, nil), nil))
	for _, c := range []struct {
		name, first, then string
		want              []string // none: nothing noted
	}{
		{"nothing new", report(2, 70, 4, 1), report(2, 70, 4, 1), nil},
		{"a tab ended", report(2, 70, 4, 1), report(3, 70, 4, 1), []string{"level=WARN", "out of memory", "ended=1", `what="a tab or another program"`, "swap_mb=3", "stalled_pct=12"}},
		{"the browser ended", report(2, 70, 4, 1), report(3, 99, 4, 1), []string{"ended=1", `what="the browser"`}},
		{"the room started again", report(9, 70, 4, 1), report(1, 70, 4, 1), []string{"ended=1"}},
		{"the browser started again", report(2, 70, 4, 1), report(2, 99, 0, 0), []string{"level=INFO", "browser ended or started again"}},
		{"tabs unloaded", report(2, 70, 4, 1), report(2, 70, 6, 2), []string{"level=INFO", "tabs unloaded", "unloaded=2", "urgent=1", "loaded=5"}},
		{"an older helper", `{"used": 1, "limit": null, "oomKills": 0}`, `{"used": 1, "limit": null, "oomKills": 1}`, []string{"what=unknown"}},
	} {
		answer = c.first
		last := f.r.checkMemory(f.ctx, nil)
		out.Reset()
		answer = c.then
		f.r.checkMemory(f.ctx, last)
		if len(c.want) == 0 && out.Len() > 0 {
			t.Errorf("%s: %s", c.name, out.String())
		}
		for _, w := range c.want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s without %q: %s", c.name, w, out.String())
			}
		}
	}
}

func TestMemoryDetails(t *testing.T) {
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/memory/detail" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"used": 2147483648, "limit": 3355443200, "oomKills": 1, "peak": 3355443200,
			"stat": {"anon": 1610612736, "shmem": 268435456}, "events": {"max": 4, "oom_kill": 1},
			"shm": {"used": 262144000, "size": 2147483648},
			"programs": [{"name": "firefox-bin", "count": 1, "rss": 1073741824, "anon": 805306368, "shmem": 1048576}]}`))
	}))
	defer desktop.Close()

	f := newFixture(t, store.RoomSettings{})
	f.r.memoryURL = desktop.URL + "/memory"
	f.h.Locks()
	rooms := f.h.MemoryDetails(f.ctx)
	if len(rooms) != 1 || rooms[0].Detail == nil || rooms[0].People != 0 {
		t.Fatalf("rooms: %+v", rooms)
	}
	d := rooms[0].Detail
	if d.Used != 2<<30 || *d.Limit != 3200<<20 || d.Stat["shmem"] != 256<<20 || d.Events["max"] != 4 ||
		d.Shm.Used != 250<<20 || len(d.Programs) != 1 || d.Programs[0].Name != "firefox-bin" || d.Programs[0].RSS != 1<<30 {
		t.Errorf("detail: %+v", d)
	}

	f.r.memoryURL = desktop.URL + "/old"
	if rooms := f.h.MemoryDetails(f.ctx); rooms[0].Detail != nil || !strings.Contains(rooms[0].Err, "too old") {
		t.Errorf("old helper: %+v", rooms[0])
	}
}
