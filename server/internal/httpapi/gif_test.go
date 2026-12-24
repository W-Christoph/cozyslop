package httpapi

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testGIF(t *testing.T, frames, w, h int, localPalette bool) []byte {
	t.Helper()
	g := &gif.GIF{}
	global := color.Palette{color.Black, color.White}
	for i := 0; i < frames; i++ {
		palette := global
		if localPalette && i%2 == 1 {
			palette = color.Palette{color.Black, color.White, color.RGBA{R: 255, A: 255}, color.Transparent}
		}
		frame := image.NewPaletted(image.Rect(0, 0, w, h), palette)
		frame.SetColorIndex(i%w, i%h, 1)
		g.Image = append(g.Image, frame)
		g.Delay = append(g.Delay, 1)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGIFFramePixels(t *testing.T) {
	for _, tc := range []struct {
		frames, w, h int
		local        bool
	}{{1, 3, 2, false}, {7, 60, 20, false}, {5, 300, 200, true}} {
		data := testGIF(t, tc.frames, tc.w, tc.h, tc.local)
		want := int64(tc.frames * tc.w * tc.h)
		got, err := gifFramePixels(bytes.NewReader(data), 1<<40)
		if err != nil || got != want {
			t.Fatalf("%+v: pixels=%d err=%v, want %d", tc, got, err, want)
		}
		// Stops counting once over the limit.
		if got, err := gifFramePixels(bytes.NewReader(data), want-1); err != nil || got <= want-1 {
			t.Fatalf("%+v: limited pixels=%d err=%v", tc, got, err)
		}
		// A file cut off anywhere is an error, never a low count.
		for _, cut := range []int{5, 13, len(data) / 2, len(data) - 1} {
			if got, err := gifFramePixels(bytes.NewReader(data[:cut]), 1<<40); err == nil {
				t.Fatalf("%+v cut at %d: pixels=%d, want an error", tc, cut, got)
			}
		}
	}
}

func TestDecodeUploadLimitsGIFFrames(t *testing.T) {
	old := maxGIFPixels
	maxGIFPixels = 10 * 60 * 20
	t.Cleanup(func() { maxGIFPixels = old })
	decode := func(frames int, all bool) error {
		t.Helper()
		name := filepath.Join(t.TempDir(), "x.gif")
		if err := os.WriteFile(name, testGIF(t, frames, 60, 20, false), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_, _, err = decodeUpload(f, all)
		return err
	}
	if err := decode(10, true); err != nil {
		t.Fatal("GIF at the limit:", err)
	}
	if err := decode(11, true); !errors.Is(err, errUnsupportedMedia) {
		t.Fatal("GIF over the limit:", err)
	}
	// Avatars decode one frame, so the frame count does not matter.
	if err := decode(11, false); err != nil {
		t.Fatal("avatar GIF:", err)
	}
}

// Go's decoder reads two kinds of extension in its own way. A frame that only
// it sees must not get past the count.
func TestGIFHiddenFrames(t *testing.T) {
	data := testGIF(t, 2, 60, 20, false)
	// The second frame: what comes before its pixels (the descriptor, a colour
	// table of two and the code size), and the pixels up to the trailer.
	at := bytes.LastIndex(data, []byte{0x2C, 0, 0, 0, 0, 60, 0, 20, 0})
	start, pixels := string(data[at:at+17]), data[at+17:]
	for name, extension := range map[string]string{
		// 13 bytes of text to Go, their end, and the frame. To others, 30
		// bytes of text.
		"plain text": "\x21\x01\x1E" + strings.Repeat("\x00", 13) + start,
		// To Go a name of no length and 33 bytes of data, their end, and the
		// frame. To others the end at once, and 49 bytes of comment.
		"application": "\x21\xFF\x00\x21\xFE\x31" + strings.Repeat("\x00", 32) + start,
	} {
		crafted := append(append(bytes.Clone(data[:at]), extension...), pixels...)
		g, err := gif.DecodeAll(bytes.NewReader(crafted))
		if err != nil || len(g.Image) != 2 {
			t.Fatalf("%s: Go does not decode the hidden frame: %v", name, err)
		}
		if got, err := gifFramePixels(bytes.NewReader(crafted), 1<<40); err == nil {
			t.Errorf("%s: pixels=%d, want an error", name, got)
		}
	}
}

// The start of a JPEG, up to its frame header (marker 0xC0 = sequential,
// 0xC2 = progressive).
func jpegStart(marker byte, w, h int, before string) string {
	return "\xFF\xD8" + before + jpegSegment(marker, string([]byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), 1, 1, 0x11, 0}))
}

func TestHeavyImages(t *testing.T) {
	jfif := jpegSegment(0xE0, "JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
	for name, tc := range map[string]struct {
		data string
		want error
	}{
		// None is a whole picture: past the limit it is not even tried.
		"progressive":           {jpegStart(0xC2, 6501, 4000, jfif), errHeavyImage},
		"progressive, 26 MP":    {jpegStart(0xC2, 6240, 4160, jfif), errUnsupportedMedia},
		"sequential":            {jpegStart(0xC0, 6501, 4000, jfif+jpegSegment(0xDB, "table")+"\xFF\xFF"+jpegSegment(0xFE, "hello")[1:]), errUnsupportedMedia},
		"sequential, in a mess": {jpegStart(0xC0, 6501, 4000, jfif+"\x00\x00"), errHeavyImage},
	} {
		if _, _, err := decodeUpload(uploadedFile(t, tc.data), false); err != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	for model, want := range map[color.Model]bool{color.NRGBA64Model: true, color.RGBA64Model: true, color.Gray16Model: true, color.NRGBAModel: false} {
		if got := heavyImage(nil, "png", model); got != want {
			t.Errorf("PNG: %v, want %v", got, want)
		}
	}
	if heavyImage(nil, "png", color.Palette{color.Black}) {
		t.Error("PNG with a palette is heavy")
	}
}

func TestSweepUploads(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for name, age := range map[string]time.Duration{
		"chat/.upload-1": 2 * time.Hour, "chat/.upload-2": time.Minute, "chat/0123.png": 2 * time.Hour,
		"avatars/.upload-3": 2 * time.Hour, "avatars/4567.png": 2 * time.Hour,
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	New(Deps{MediaDir: dir})
	left, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
	hidden, _ := filepath.Glob(filepath.Join(dir, "*", ".*"))
	left = append(left, hidden...)
	slices.Sort(left)
	left = slices.Compact(left)
	want := []string{filepath.Join(dir, "avatars/4567.png"), filepath.Join(dir, "chat/.upload-2"), filepath.Join(dir, "chat/0123.png")}
	if !slices.Equal(left, want) {
		t.Fatalf("left: %v, want %v", left, want)
	}
}
