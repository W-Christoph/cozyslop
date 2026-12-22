package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const secret = "SECRET-52.5200N"

// photoExif is an Exif block with an orientation, and a place behind it.
func photoExif(order binary.AppendByteOrder, orientation uint16) []byte {
	b := []byte("MM\x00*")
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		b = []byte("II*\x00")
	}
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 2)
	for _, e := range [][2]uint16{{0x010F, 2}, {0x0112, orientation}} { // maker, orientation
		b = order.AppendUint16(b, e[0])
		b = order.AppendUint16(b, 3)
		b = order.AppendUint32(b, 1)
		b = order.AppendUint16(b, e[1])
		b = append(b, 0, 0)
	}
	return append(append(b, 0, 0, 0, 0), secret...)
}

func photoPixels() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	for y := range 20 {
		for x := range 40 {
			c := img.NRGBAAt(x, y)
			img.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, 255})
		}
	}
	return img
}

func jpegSegment(marker byte, body string) string {
	return string(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(body)+2))) + body
}

func pngChunk(typ, body string) string {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	b = append(b, typ+body...)
	return string(binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE([]byte(typ+body))))
}

func webpChunk(typ, body string) string {
	b := string(binary.LittleEndian.AppendUint32([]byte(typ), uint32(len(body)))) + body
	if len(body)%2 == 1 {
		b += "\x00"
	}
	return b
}

func webpFile(chunks string) string {
	return "RIFF" + string(binary.LittleEndian.AppendUint32(nil, uint32(len(chunks)+4))) + "WEBP" + chunks
}

// A single lossless pixel.
func webpPixel(t *testing.T) string {
	data, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	return string(data[12:])
}

// taggedPhoto returns an image full of metadata, and what must be left of it.
func taggedPhoto(t *testing.T, ext string, exif []byte, orientation int) (tagged, want string) {
	t.Helper()
	var buf bytes.Buffer
	kept := ""
	if orientation > 1 {
		kept = string(orientationExif(orientation))
	}
	switch ext {
	case "jpg":
		if err := jpeg.Encode(&buf, photoPixels(), nil); err != nil {
			t.Fatal(err)
		}
		plain := buf.String()[2:]
		jfif, icc := jpegSegment(0xE0, "JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"), jpegSegment(0xE2, "ICC_PROFILE\x00\x01\x01colours")
		if kept != "" {
			kept = jpegSegment(0xE1, "Exif\x00\x00"+kept)
		}
		tagged = "\xFF\xD8" + jfif + jpegSegment(0xE1, "Exif\x00\x00"+string(exif)) + jpegSegment(0xE1, "http://ns.adobe.com/xap/1.0/\x00"+secret) +
			icc + jpegSegment(0xE2, "MPF\x00"+secret) + jpegSegment(0xED, "Photoshop 3.0\x00"+secret) + jpegSegment(0xFE, secret) +
			plain + "\xFF\xD8" + jpegSegment(0xE1, "Exif\x00\x00"+string(exif)) + secret // a second picture behind the first
		return tagged, "\xFF\xD8" + jfif + kept + icc + plain
	case "png":
		if err := png.Encode(&buf, photoPixels()); err != nil {
			t.Fatal(err)
		}
		head, rest := buf.String()[:33], buf.String()[33:] // the signature and IHDR come first
		gamma := pngChunk("gAMA", "\x00\x00\xb1\x8f")
		if kept != "" {
			kept = pngChunk("eXIf", kept)
		}
		tagged = head + gamma + pngChunk("eXIf", string(exif)) + pngChunk("tEXt", "Comment\x00"+secret) + pngChunk("iTXt", secret) +
			pngChunk("zTXt", secret) + pngChunk("tIME", "1234567") + pngChunk("prVt", secret) + rest + secret
		return tagged, head + gamma + kept + rest
	default:
		pixel := webpPixel(t)
		flags := "\x20" // colour profile
		icc := webpChunk("ICCP", "colours")
		if kept != "" {
			flags, kept = "\x28", webpChunk("EXIF", kept)
		}
		size := "\x00\x00\x00\x00\x00\x00\x00\x00\x00"
		tagged = webpFile(webpChunk("VP8X", "\x2c"+size)+icc+pixel+webpChunk("EXIF", string(exif))+webpChunk("XMP ", secret)+webpChunk("PRIV", secret)) + secret
		return tagged, webpFile(webpChunk("VP8X", flags+size) + icc + pixel + kept)
	}
}

func uploadedFile(t *testing.T, data string) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "upload"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if _, err := f.WriteString(data); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestStripUpload(t *testing.T) {
	for _, ext := range []string{"jpg", "png", "webp"} {
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			for _, orientation := range []int{1, 6} {
				tagged, want := taggedPhoto(t, ext, photoExif(order, uint16(orientation)), orientation)
				f := uploadedFile(t, tagged)
				before, format, err := decodeUpload(f, true)
				if err != nil || format != ext {
					t.Fatalf("%s: %q %v", ext, format, err)
				}
				if err := stripUpload(f, ext); err != nil {
					t.Fatalf("%s: %v", ext, err)
				}
				got, err := os.ReadFile(f.Name())
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(got), "SECRET") || string(got) != want {
					t.Errorf("%s, %v, orientation %d:\n got %q\nwant %q", ext, order, orientation, got, want)
				}
				f.Seek(0, 0)
				after, _, err := decodeUpload(f, true)
				if err != nil || !reflect.DeepEqual(before, after) {
					t.Errorf("%s: the picture changed: %v", ext, err)
				}
				// Nothing is left to remove.
				if err := stripUpload(f, ext); err != nil {
					t.Fatal(err)
				}
				if again, _ := os.ReadFile(f.Name()); !bytes.Equal(again, got) {
					t.Errorf("%s: not stable", ext)
				}
			}
		}
	}
}

func TestStripUploadKeepsGIF(t *testing.T) {
	data := testGIF(t, 2, 4, 4, false)
	f := uploadedFile(t, string(data))
	if err := stripUpload(f, "gif"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(f.Name()); !bytes.Equal(got, data) {
		t.Fatal("GIF changed")
	}
}

// Damaged files must neither crash the server nor get through with their
// metadata.
func TestStripDamaged(t *testing.T) {
	for ext, strip := range map[string]func([]byte) ([]byte, error){"jpg": stripJPEG, "png": stripPNG, "webp": stripWebP} {
		tagged, _ := taggedPhoto(t, ext, photoExif(binary.BigEndian, 6), 6)
		for n := range len(tagged) {
			if out, err := strip([]byte(tagged[:n])); err == nil && bytes.Contains(out, []byte("SECRET")) {
				t.Fatalf("%s cut at %d kept its metadata", ext, n)
			}
			for _, b := range []byte{0, 0x7F, 0xFF} {
				damaged := []byte(tagged)
				damaged[n] = b
				strip(damaged)
			}
		}
	}
}

func TestExifOrientation(t *testing.T) {
	good := photoExif(binary.BigEndian, 8)
	if o := exifOrientation(good); o != 8 {
		t.Fatalf("orientation %d", o)
	}
	for name, exif := range map[string][]byte{
		"empty": nil, "no header": []byte("not exif"), "out of range": photoExif(binary.BigEndian, 9),
		"offset past the end": []byte("MM\x00*\xff\xff\xff\xff"), "cut off": good[:20],
	} {
		if o := exifOrientation(exif); o != 0 {
			t.Errorf("%s: %d", name, o)
		}
	}
}
