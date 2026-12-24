package httpapi

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

func box(typ string, parts ...string) string {
	body := strings.Join(parts, "")
	return string(binary.BigEndian.AppendUint32(nil, uint32(len(body)+8))) + typ + body
}

func u32(values ...uint32) string {
	var b []byte
	for _, v := range values {
		b = binary.BigEndian.AppendUint32(b, v)
	}
	return string(b)
}

// testMP4 is a movie with a picture track and a track of places, and what must
// be left of it. The places are in two chunks: two samples, then one.
func testMP4(wide bool) (tagged, want string) {
	build := func(clean bool) string {
		pick := func(tagged, cleaned string) string {
			if clean {
				return cleaned
			}
			return tagged
		}
		gone := func(b string) string { // the same length, as free space
			return pick(b, b[:4]+"free"+strings.Repeat("\x00", len(b)-8))
		}
		times := pick("TIMETIME", strings.Repeat("\x00", 8))
		long := pick("TIMETIMETIMETIME", strings.Repeat("\x00", 16))
		head := box("ftyp", "qt  \x00\x00\x00\x00qt  ") + gone(box("uuid", secret)) + gone(box("free", secret))
		picture := strings.Repeat("P", 20)
		first, second := secret+secret, secret
		data := box("mdat", picture, pick(first, strings.Repeat("\x00", len(first))), picture, pick(second, strings.Repeat("\x00", len(second))))
		at := uint32(len(head) + 8 + len(picture))
		chunks := box("stco", u32(0, 2, at, at+uint32(len(first)+len(picture))))
		if wide {
			chunks = box("co64", u32(0, 2, 0, at, 0, at+uint32(len(first)+len(picture))))
		}
		n := uint32(len(secret))
		sizes := box("stsz", u32(0, 0, 3, n, n, n))
		if wide {
			sizes = box("stsz", u32(0, n, 3))
		}
		trak := func(kind string, tables ...string) string {
			return box("trak", box("tkhd", "\x00\x00\x00\x07", times, "rest"), gone(box("udta", secret)), gone(box("meta", secret)),
				box("mdia", box("mdhd", "\x01\x00\x00\x00", long, "rest"), box("hdlr", u32(0, 0), kind, "name"), box("minf", box("stbl", tables...))))
		}
		return head + data + box("moov", box("mvhd", u32(0), times, "rest"), gone(box("udta", box("\xa9xyz", secret))), trak("vide"),
			gone(trak("meta", chunks, box("stsc", u32(0, 2, 1, 2, 1, 2, 1, 1)), sizes)), gone(box("meta", secret))) + gone(box("sefd", secret))
	}
	return build(false) + "tail", build(true)
}

func webmElement(id, body string) string {
	return id + string(binary.BigEndian.AppendUint64(nil, 1<<56|uint64(len(body)))) + body
}

func webmFreed(b string) string {
	n := len(b) - 2
	if n < 127 {
		return "\xEC" + string([]byte{0x80 | byte(n)}) + strings.Repeat("\x00", n)
	}
	return webmElement("\xEC", strings.Repeat("\x00", len(b)-9))
}

// testWebM is a video as a browser records it (open segment and clusters) or
// as a converter writes it, and what must be left of it.
func testWebM(open bool) (tagged, want string) {
	build := func(gone func(string) string) string {
		nest := func(id, body string) string {
			if open {
				return id + "\x01\xff\xff\xff\xff\xff\xff\xff" + body
			}
			return webmElement(id, body)
		}
		info := webmElement("\x15\x49\xA9\x66", gone(webmElement("\xBF", "crc4"))+webmElement("\x2A\xD7\xB1", "\x0f\x42\x40")+
			gone(webmElement("\x44\x61", secret))+gone(webmElement("\x7B\xA9", secret))+webmElement("\x4D\x80", "app"))
		cluster := nest("\x1F\x43\xB6\x75", webmElement("\xE7", "\x00")+webmElement("\xA3", "picture"))
		return webmElement("\x1A\x45\xDF\xA3", "webm") + nest("\x18\x53\x80\x67", info+webmElement("\x16\x54\xAE\x6B", "tracks")+
			gone("\xEC\x8f"+secret)+cluster+cluster+gone(webmElement("\x12\x54\xC3\x67", strings.Repeat(secret, 20)))+gone(webmElement("\x19\x41\xA4\x69", secret)))
	}
	return build(func(b string) string { return b }) + "\x00tail", build(webmFreed)
}

func TestStripVideo(t *testing.T) {
	for _, ext := range []string{"mp4", "webm"} {
		for _, variant := range []bool{false, true} {
			tagged, want := testMP4(variant)
			if ext == "webm" {
				tagged, want = testWebM(variant)
			}
			f := uploadedFile(t, tagged)
			for range 2 { // the second time there is nothing left to remove
				if err := stripVideo(f, ext); err != nil {
					t.Fatalf("%s, %v: %v", ext, variant, err)
				}
				if got, _ := os.ReadFile(f.Name()); string(got) != want {
					t.Fatalf("%s, %v:\n got %q\nwant %q", ext, variant, got, want)
				}
			}
		}
	}
}

func TestStripVideoRejects(t *testing.T) {
	header := func(kind string) string { return box("mdia", box("hdlr", u32(0, 0), kind)) }
	for name, moov := range map[string]string{
		"data without a header":        box("ftyp", "heic") + box("mdat", secret),
		"a header that is cut off":     box("mdat", secret) + box("moov", "12345678")[:12],
		"no kind of track":             box("moov", box("trak", box("mdia"))),
		"a box longer than its parent": box("moov", u32(99)+"trak"),
		"data track in fragments":      box("moov", box("mvex"), box("trak", header("meta"))),
		"chunks written over and over": box("moov", box("trak", box("mdia", box("hdlr", u32(0, 0), "meta"), box("minf", box("stbl",
			box("stco", u32(0, 3, 0, 0, 0)), box("stsc", u32(0, 1, 1, 1, 1)), box("stsz", u32(0, 0xFFFFFFFF, 3))))))),
	} {
		if err := stripVideo(uploadedFile(t, moov), "mp4"); err != errUnsupportedMedia {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Damaged files must neither crash the server, nor grow, nor get through with
// their metadata.
func TestStripDamagedVideo(t *testing.T) {
	for _, ext := range []string{"mp4", "webm"} {
		tagged, _ := testMP4(false)
		if ext == "webm" {
			tagged, _ = testWebM(true)
		}
		f := uploadedFile(t, "")
		strip := func(data []byte) ([]byte, error) {
			if err := f.Truncate(0); err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteAt(data, 0); err != nil {
				t.Fatal(err)
			}
			err := stripVideo(f, ext)
			got, readErr := os.ReadFile(f.Name())
			if readErr != nil || len(got) > len(data) {
				t.Fatalf("%s: %d bytes became %d, %v", ext, len(data), len(got), readErr)
			}
			return got, err
		}
		for n := range len(tagged) {
			got, err := strip([]byte(tagged[:n]))
			if err == nil && bytes.Contains(got, []byte("SECRET")) {
				t.Fatalf("%s cut at %d kept its metadata", ext, n)
			}
			for _, b := range []byte{0, 1, 0x7F, 0xFF} {
				damaged := []byte(tagged)
				damaged[n] = b
				strip(damaged)
			}
		}
	}
}

// A WebM of nothing but tiny elements would take ages to go through.
func TestStripWebMManyElements(t *testing.T) {
	old := maxWebMElements
	maxWebMElements = 100
	t.Cleanup(func() { maxWebMElements = old })
	if err := stripVideo(uploadedFile(t, strings.Repeat("\xA3\x80", 100)), "webm"); err != nil {
		t.Fatal("at the limit:", err)
	}
	if err := stripVideo(uploadedFile(t, strings.Repeat("\xA3\x80", 101)), "webm"); err != errUnsupportedMedia {
		t.Fatal("over the limit:", err)
	}
}
