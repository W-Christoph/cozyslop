package hub

import (
	"cmp"
	"hash/fnv"
	"math"
	"slices"

	"cozycast/internal/store"
)

// anonColors are the name colours of anonymous people, who all have the same
// name and picture. They were searched for the greatest difference between any
// two, also after the web client has darkened them for the light theme. a and
// b are the colour's place in OKLab times 1000: its hue and strength, without
// the lightness, which the themes change.
var anonColors = [...]struct {
	hex  string
	a, b float64
}{
	{"#fb6251", 166, 93},
	{"#e49967", 66, 90},
	{"#e0ca06", -34, 170},
	{"#06e006", -211, 162},
	{"#83fc9b", -147, 90},
	{"#3ccddd", -108, -53},
	{"#1fa2f9", -69, -150},
	{"#a5a5fd", 28, -122},
	{"#d783fc", 131, -132},
	{"#ea51fb", 212, -157},
	{"#fb51b7", 222, -49},
	{"#ec93bf", 117, -22},
}

// anonColorApart is how far apart in OKLab two colours in a room should be.
const anonColorApart = 160

func anonColorIndex(hex string) int {
	for i, c := range anonColors {
		if c.hex == hex {
			return i
		}
	}
	return -1
}

// anonColorLocked picks the name colour of an anonymous person who joins:
// the one they have in the chat or else the one of their id, unless that is
// too close to somebody else's.
func (r *Room) anonColorLocked(m *member, history []store.ChatMessage) string {
	h := fnv.New32a()
	h.Write([]byte(m.anonID))
	want := int(h.Sum32() % uint32(len(anonColors)))
	var used [len(anonColors)]int    // by how many in the room
	var inChat [len(anonColors)]bool // on somebody else's message
	for _, msg := range history {
		if i := anonColorIndex(msg.NameColor); i < 0 || !msg.Anonymous {
			continue
		} else if msg.Identity == m.key {
			want = i
		} else {
			inChat[i] = true
		}
	}
	for _, other := range r.members {
		if i := anonColorIndex(other.anonColor); i >= 0 && other != m {
			used[i]++
		}
	}
	return anonColors[pickAnonColor(want, used, inChat)].hex
}

func pickAnonColor(want int, used [len(anonColors)]int, inChat [len(anonColors)]bool) int {
	type choice struct {
		i     int
		apart float64 // from the closest colour in the room
	}
	choices := make([]choice, len(anonColors))
	for i, c := range anonColors {
		choices[i] = choice{i, math.Inf(1)}
		for j, other := range anonColors {
			if used[j] > 0 {
				choices[i].apart = min(choices[i].apart, math.Hypot(c.a-other.a, c.b-other.b))
			}
		}
	}
	first := func(x, y bool) int { // true before false
		switch {
		case x == y:
			return 0
		case x:
			return -1
		}
		return 1
	}
	return slices.MinFunc(choices, func(x, y choice) int {
		clear := x.apart >= anonColorApart
		if c := first(clear, y.apart >= anonColorApart); c != 0 {
			return c
		}
		wanted := first(x.i == want, y.i == want)
		if clear {
			return cmp.Or(first(!inChat[x.i], !inChat[y.i]), wanted, cmp.Compare(y.apart, x.apart))
		}
		return cmp.Or(cmp.Compare(used[x.i], used[y.i]), cmp.Compare(y.apart, x.apart), wanted)
	}).i
}
