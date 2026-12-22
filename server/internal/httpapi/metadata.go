package httpapi

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
)

// Phones write where and when a photo was taken, and with which device, into
// the file. Chat media is served as uploaded, so that is cut out first. The
// picture itself is copied byte for byte, never compressed again. Only parts
// known to matter for showing it are kept: a list of what to remove would
// miss whatever the next camera adds.

// stripUpload removes the metadata of an uploaded image from its file. The
// image must have passed decodeUpload. GIFs stay as they are: cameras do not
// write them.
func stripUpload(f *os.File, ext string) error {
	strip := map[string]func([]byte) ([]byte, error){"jpg": stripJPEG, "png": stripPNG, "webp": stripWebP}[ext]
	if strip == nil {
		return nil
	}
	decodeSlots <- struct{}{}
	defer func() { <-decodeSlots }()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	stripped, err := strip(data)
	if err != nil || bytes.Equal(stripped, data) {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.WriteAt(stripped, 0)
	return err
}

var exifHeader = []byte("Exif\x00\x00")

// stripJPEG keeps the segments a decoder needs and ends the file at the end
// of the image: phones append more pictures, or a short video, after it.
func stripJPEG(data []byte) ([]byte, error) {
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, errUnsupportedMedia
	}
	out := append(make([]byte, 0, len(data)), 0xFF, 0xD8)
	oriented := false
	for i := 2; ; {
		// Anything before the next marker is ignored by decoders, and so are
		// restart markers here. The marker may have fill bytes before it.
		for i+1 < len(data) && (data[i] != 0xFF || data[i+1] == 0 || data[i+1] == 0xFF || data[i+1]&^7 == 0xD0) {
			i++
		}
		if i+1 >= len(data) {
			return nil, errUnsupportedMedia
		}
		marker := data[i+1]
		if marker == 0xD9 {
			return append(out, 0xFF, 0xD9), nil
		}
		if i+4 > len(data) {
			return nil, errUnsupportedMedia
		}
		end := i + 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if end < i+4 || end > len(data) {
			return nil, errUnsupportedMedia
		}
		body := data[i+4 : end]
		keep := true
		switch {
		case marker == 0xE0:
			keep = bytes.HasPrefix(body, []byte("JFIF\x00"))
		case marker == 0xE1:
			keep = false
			if exif, ok := bytes.CutPrefix(body, exifHeader); ok && !oriented {
				if o := exifOrientation(exif); o > 1 {
					oriented = true
					exif = append(bytes.Clone(exifHeader), orientationExif(o)...)
					out = append(out, 0xFF, 0xE1)
					out = binary.BigEndian.AppendUint16(out, uint16(len(exif)+2))
					out = append(out, exif...)
				}
			}
		case marker == 0xE2:
			keep = bytes.HasPrefix(body, []byte("ICC_PROFILE\x00"))
		case marker == 0xEE: // says how the colours are stored
			keep = bytes.HasPrefix(body, []byte("Adobe"))
		case marker > 0xE2 && marker <= 0xEF, marker == 0xFE: // other application data, comments
			keep = false
		}
		if marker == 0xDA { // the compressed picture follows its header
			for end+1 < len(data) && (data[end] != 0xFF || data[end+1] == 0 || data[end+1]&^7 == 0xD0) {
				end++
			}
		}
		if keep {
			out = append(out, data[i:end]...)
		}
		i = end
	}
}

var pngChunks = map[string]bool{
	"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true, "tRNS": true,
	// colours and pixel shape
	"cHRM": true, "gAMA": true, "iCCP": true, "sBIT": true, "sRGB": true, "cICP": true, "mDCV": true, "cLLI": true, "bKGD": true, "pHYs": true,
	// animation
	"acTL": true, "fcTL": true, "fdAT": true,
}

func stripPNG(data []byte) ([]byte, error) {
	const signature = 8
	if len(data) < signature {
		return nil, errUnsupportedMedia
	}
	out := append(make([]byte, 0, len(data)), data[:signature]...)
	oriented := false
	for rest := data[signature:]; ; {
		if len(rest) < 12 { // length, type, checksum
			return nil, errUnsupportedMedia
		}
		n := int64(binary.BigEndian.Uint32(rest)) + 12
		if n > int64(len(rest)) {
			return nil, errUnsupportedMedia
		}
		chunk, typ := rest[:n], string(rest[4:8])
		rest = rest[n:]
		if pngChunks[typ] {
			out = append(out, chunk...)
		}
		if typ == "eXIf" && !oriented {
			if o := exifOrientation(chunk[8 : n-4]); o > 1 {
				oriented = true
				body := append([]byte("eXIf"), orientationExif(o)...)
				out = binary.BigEndian.AppendUint32(out, uint32(len(body)-4))
				out = append(out, body...)
				out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
			}
		}
		if typ == "IEND" {
			return out, nil
		}
	}
}

var webpChunks = map[string]bool{
	"VP8X": true, "VP8 ": true, "VP8L": true, "ALPH": true, "ICCP": true, "ANIM": true, "ANMF": true,
}

func stripWebP(data []byte) ([]byte, error) {
	const (
		header   = 12 // "RIFF", size, "WEBP"
		xmpFlag  = 1 << 2
		exifFlag = 1 << 3
	)
	if len(data) < header {
		return nil, errUnsupportedMedia
	}
	out := append(make([]byte, 0, len(data)), data[:header]...)
	flags, orientation := -1, 0 // where VP8X says what else is in the file
	rest := data[header:]
	if size := int64(binary.LittleEndian.Uint32(data[4:])) - 4; size >= 0 && size < int64(len(rest)) {
		rest = rest[:size]
	}
	for len(rest) >= 8 {
		typ, n := string(rest[:4]), int64(binary.LittleEndian.Uint32(rest[4:]))+8
		if n > int64(len(rest)) {
			if webpChunks[typ] {
				return nil, errUnsupportedMedia
			}
			break // cut off after the picture
		}
		chunk := rest[:n]
		rest = rest[min(n+(n&1), int64(len(rest))):]
		if typ == "EXIF" && orientation == 0 {
			orientation = exifOrientation(bytes.TrimPrefix(chunk[8:], exifHeader))
		}
		if !webpChunks[typ] {
			continue
		}
		if typ == "VP8X" && n > 8 {
			flags = len(out) + 8
		}
		out = append(out, chunk...)
		if n&1 == 1 {
			out = append(out, 0)
		}
	}
	if flags >= 0 {
		out[flags] &^= xmpFlag | exifFlag
		if orientation > 1 {
			out[flags] |= exifFlag
			exif := orientationExif(orientation)
			out = append(out, "EXIF"...)
			out = binary.LittleEndian.AppendUint32(out, uint32(len(exif)))
			out = append(out, exif...)
		}
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}

const orientationTag = 0x0112

// exifOrientation reads how a photo has to be turned (1 to 8, 1 = not at
// all). 0 = not given.
func exifOrientation(exif []byte) int {
	if len(exif) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(exif[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 0
	}
	at := int64(order.Uint32(exif[4:]))
	if at+2 > int64(len(exif)) {
		return 0
	}
	entries := exif[at+2:]
	for n := order.Uint16(exif[at:]); n > 0 && len(entries) >= 12; n-- {
		if order.Uint16(entries) == orientationTag {
			// A single 16-bit number is stored in the entry itself.
			if o := order.Uint16(entries[8:]); order.Uint16(entries[2:]) == 3 && o >= 1 && o <= 8 {
				return int(o)
			}
			return 0
		}
		entries = entries[12:]
	}
	return 0
}

// orientationExif is an Exif block that says nothing but the orientation.
func orientationExif(orientation int) []byte {
	return []byte{
		'M', 'M', 0, '*', 0, 0, 0, 8, // big-endian, the entries start at byte 8
		0, 1, // one entry: tag, type (16-bit number), count, value
		orientationTag >> 8, orientationTag & 0xFF, 0, 3, 0, 0, 0, 1, 0, byte(orientation), 0, 0,
		0, 0, 0, 0, // no further entries
	}
}
