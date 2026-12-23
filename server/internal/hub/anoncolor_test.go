package hub

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"cozycast/internal/store"
)

func TestPickAnonColor(t *testing.T) {
	const n = len(anonColors)
	apart := func(i, j int) float64 {
		return math.Hypot(anonColors[i].a-anonColors[j].a, anonColors[i].b-anonColors[j].b)
	}
	for range 2000 {
		var used [n]int
		var here []int
		for k := range 2 * n {
			got := pickAnonColor(rand.IntN(n), used, [n]bool{})
			for _, other := range here {
				if k < 3 && apart(got, other) < anonColorApart {
					t.Fatalf("%s given next to %s, %d in the room", anonColors[got].hex, anonColors[other].hex, k)
				}
			}
			if used[got] != k/n {
				t.Fatalf("%s given again before the others, %d in the room", anonColors[got].hex, k)
			}
			used[got]++
			here = append(here, got)
		}
	}
	for want := range n {
		requireEqual(t, pickAnonColor(want, [n]int{}, [n]bool{}), want)
		var inChat [n]bool
		inChat[want] = true
		if pickAnonColor(want, [n]int{}, inChat) == want {
			t.Fatal("colour of somebody else's message given with others free")
		}
	}
}

func TestAnonColors(t *testing.T) {
	f := newFixture(t, store.RoomSettings{Name: "main", Access: "public"})
	seen := map[string]string{}
	var clients []*Client
	for i := range len(anonColors) {
		id := fmt.Sprintf("anon%d", i)
		c, rec := f.join(anon(id))
		clients = append(clients, c)
		color := rec.wait(t, "welcome").(welcomeMsg).Self.NameColor
		if other, ok := seen[color]; ok || color == "" {
			t.Fatalf("%s got %q, like %q", id, color, other)
		}
		seen[color] = id
	}

	// Another tab changes nothing.
	last := len(clients) - 1
	id := anon(fmt.Sprintf("anon%d", last))
	tab, rec := f.join(id)
	color := rec.wait(t, "welcome").(welcomeMsg).Self.NameColor
	requireEqual(t, seen[color], id.AnonID)

	// Whoever wrote in the chat has the same colour when they come back.
	f.r.Handle(f.ctx, tab, ClientMsg{Type: "chat_send", Body: "hello"})
	requireEqual(t, rec.wait(t, "chat").(chatMsg).Message.NameColor, color)
	f.r.Leave(f.ctx, tab)
	for _, c := range clients {
		f.r.Leave(f.ctx, c)
	}
	_, rec = f.join(anon("newcomer"))
	if rec.wait(t, "welcome").(welcomeMsg).Self.NameColor == color {
		t.Fatal("newcomer got the colour of somebody else's message")
	}
	f.r.Leave(f.ctx, f.r.members["a:newcomer"].clientList()[0])
	_, rec = f.join(id)
	requireEqual(t, rec.wait(t, "welcome").(welcomeMsg).Self.NameColor, color)
}
