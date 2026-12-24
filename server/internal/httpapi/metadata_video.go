package httpapi

import (
	"encoding/binary"
	"errors"
	"io"
	"math/bits"
	"os"
	"slices"
)

// Videos are cleaned in place: what is not needed to play them is overwritten
// with zeros and marked as free space. Nothing moves, so the positions noted
// all over these files stay right, and even a large video is not rewritten.

// maxMovieHeader bounds the part of an MP4 that is read into memory.
const maxMovieHeader = 64 << 20

// maxWebMElements bounds the reads and writes one WebM can cause. A recorder
// writes about a hundred elements a second, so this is hours of video.
var maxWebMElements = 1_000_000

func stripVideo(f *os.File, ext string) error {
	decodeSlots <- struct{}{}
	defer func() { <-decodeSlots }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if ext == "webm" {
		return stripWebM(f, info.Size())
	}
	return stripMP4(f, info.Size())
}

var zeros [32 << 10]byte

// zeroFile overwrites the bytes from start up to end.
func zeroFile(f *os.File, start, end int64) error {
	for start < end {
		n, err := f.WriteAt(zeros[:min(end-start, int64(len(zeros)))], start)
		if err != nil {
			return err
		}
		start += int64(n)
	}
	return nil
}

// The boxes of an MP4 that are kept, by the box they are in ("" = the file).
var mp4Boxes = map[string][]string{
	"":     {"ftyp", "styp", "moov", "moof", "mdat", "sidx", "mfra", "wide"},
	"moov": {"mvhd", "trak", "mvex", "iods", "pssh"},
	"trak": {"tkhd", "tapt", "edts", "mdia"},
	"mdia": {"mdhd", "hdlr", "elng", "minf"},
}

// stripMP4 cleans an MP4 or QuickTime file. Phones note the place in several
// boxes of the movie header (udta, meta), some cameras as a track of its own.
func stripMP4(f *os.File, size int64) error {
	data, movie := false, false
	for pos := int64(0); pos < size; {
		if size-pos < 8 {
			if err := f.Truncate(pos); err != nil {
				return err
			}
			break
		}
		var head [16]byte
		if _, err := f.ReadAt(head[:min(16, size-pos)], pos); err != nil {
			return err
		}
		body, n := pos+8, int64(binary.BigEndian.Uint32(head[:]))
		if n == 1 {
			body, n = pos+16, int64(binary.BigEndian.Uint64(head[8:]))
		}
		end := pos + n
		toEOF := n < body-pos || n > size-pos // 0 = up to the end; others are cut off or not a box
		if toEOF {
			end = size
		}
		typ := string(head[4:8])
		switch {
		case !slices.Contains(mp4Boxes[""], typ):
			if toEOF {
				copy(head[:], "\x00\x00\x00\x00")
				body = pos + 8
			}
			copy(head[4:], "free")
			if _, err := f.WriteAt(head[:8], pos); err != nil {
				return err
			}
			if err := zeroFile(f, body, end); err != nil {
				return err
			}
		case typ == "mdat":
			data = true
		case typ == "moov":
			movie = true
			if n != 0 && toEOF || body > end || end-body > maxMovieHeader {
				return errUnsupportedMedia
			}
			moov := make([]byte, end-body)
			if _, err := f.ReadAt(moov, body); err != nil {
				return err
			}
			if err := stripMovie(f, size, moov); err != nil {
				return err
			}
			if _, err := f.WriteAt(moov, body); err != nil {
				return err
			}
		}
		pos = end
	}
	if data && !movie { // cannot be played, nor be told what is in the data
		return errUnsupportedMedia
	}
	return nil
}

type mp4Box struct {
	typ  string
	name []byte // the type, where it is in the file
	body []byte
}

func (b mp4Box) blank() {
	copy(b.name, "free")
	clear(b.body)
}

// mp4Children splits the body of a box into the boxes in it.
func mp4Children(data []byte) ([]mp4Box, error) {
	var boxes []mp4Box
	for len(data) >= 8 {
		head, n := uint64(8), uint64(binary.BigEndian.Uint32(data))
		switch {
		case n == 0:
			n = uint64(len(data))
		case n == 1 && len(data) >= 16:
			head, n = 16, binary.BigEndian.Uint64(data[8:])
		}
		if n < head || n > uint64(len(data)) {
			return nil, errUnsupportedMedia
		}
		boxes = append(boxes, mp4Box{string(data[4:8]), data[4:8], data[head:n]})
		data = data[n:]
	}
	clear(data) // too short for a box
	return boxes, nil
}

// mp4Keep blanks the boxes in data that parent does not need, and returns the
// others.
func mp4Keep(parent string, data []byte) ([]mp4Box, error) {
	boxes, err := mp4Children(data)
	return slices.DeleteFunc(boxes, func(b mp4Box) bool {
		keep := slices.Contains(mp4Boxes[parent], b.typ)
		if !keep {
			b.blank()
		}
		return !keep
	}), err
}

func mp4Find(boxes []mp4Box, typ string) []byte {
	for _, b := range boxes {
		if b.typ == typ {
			return b.body
		}
	}
	return nil
}

// clearTimes blanks when a movie, track or its media was made and changed.
func clearTimes(header []byte) {
	n := 8
	if len(header) > 0 && header[0] == 1 { // version with 64-bit times
		n = 16
	}
	if len(header) >= 4+n {
		clear(header[4 : 4+n])
	}
}

func stripMovie(f *os.File, size int64, moov []byte) error {
	boxes, err := mp4Keep("moov", moov)
	if err != nil {
		return err
	}
	clearTimes(mp4Find(boxes, "mvhd"))
	fragmented := mp4Find(boxes, "mvex") != nil
	for _, trak := range boxes {
		if trak.typ != "trak" {
			continue
		}
		parts, err := mp4Keep("trak", trak.body)
		if err != nil {
			return err
		}
		clearTimes(mp4Find(parts, "tkhd"))
		media, err := mp4Keep("mdia", mp4Find(parts, "mdia"))
		if err != nil {
			return err
		}
		clearTimes(mp4Find(media, "mdhd"))
		hdlr := mp4Find(media, "hdlr")
		if len(hdlr) < 12 {
			return errUnsupportedMedia
		}
		if kind := string(hdlr[8:12]); kind == "vide" || kind == "soun" {
			continue
		}
		// Any other track may hold the places the camera passed. Browsers
		// show none of them, so it goes, with its data. In a file made of
		// fragments that data is described elsewhere; no camera is known to
		// write one with such a track.
		if fragmented {
			return errUnsupportedMedia
		}
		if err := zeroSamples(f, size, mp4Find(media, "minf")); err != nil {
			return err
		}
		trak.blank()
	}
	return nil
}

// zeroSamples overwrites the data of a track, which is spread over the file in
// chunks of one or more samples.
func zeroSamples(f *os.File, size int64, minf []byte) error {
	boxes, err := mp4Children(minf)
	if err != nil {
		return err
	}
	if boxes, err = mp4Children(mp4Find(boxes, "stbl")); err != nil {
		return err
	}
	// Each table: version and flags, the number of entries, the entries.
	table := func(typ string, head, width int) ([]byte, int, error) {
		b := mp4Find(boxes, typ)
		if b == nil {
			return nil, 0, nil
		}
		if len(b) < head {
			return nil, 0, errUnsupportedMedia
		}
		n := int(binary.BigEndian.Uint32(b[head-4:]))
		if n > (len(b)-head)/width {
			return nil, 0, errUnsupportedMedia
		}
		return b[head:], n, nil
	}
	width := 4
	offsets, chunks, err := table("stco", 8, 4)
	if err == nil && offsets == nil {
		width = 8
		offsets, chunks, err = table("co64", 8, 8)
	}
	if err != nil || chunks == 0 {
		return err
	}
	runs, runCount, err := table("stsc", 8, 12) // first chunk, samples per chunk, description
	if err != nil {
		return err
	}
	stsz := mp4Find(boxes, "stsz") // one size for all, or one for each
	if len(stsz) < 12 || runCount == 0 {
		return errUnsupportedMedia
	}
	fixed, samples := int64(binary.BigEndian.Uint32(stsz[4:])), int64(binary.BigEndian.Uint32(stsz[8:]))
	sizes := stsz[12:]
	if fixed == 0 && samples > int64(len(sizes)/4) {
		return errUnsupportedMedia
	}

	run, done, zeroed := 0, int64(0), int64(0)
	for i := range chunks {
		for run+1 < runCount && int64(binary.BigEndian.Uint32(runs[(run+1)*12:])) <= int64(i)+1 {
			run++
		}
		count := min(int64(binary.BigEndian.Uint32(runs[run*12+4:])), samples-done)
		var length int64
		switch {
		case fixed > 0 && count > size/fixed:
			length = size // more than there is
		case fixed > 0:
			length = fixed * count
		default:
			for j := range count {
				length += int64(binary.BigEndian.Uint32(sizes[(done+j)*4:]))
			}
		}
		done += count
		var start uint64
		if width == 8 {
			start = binary.BigEndian.Uint64(offsets[i*8:])
		} else {
			start = uint64(binary.BigEndian.Uint32(offsets[i*4:]))
		}
		if start >= uint64(size) {
			continue
		}
		length = min(length, size-int64(start))
		// Chunks do not overlap; without this a small file could ask for
		// hours of writing.
		if zeroed += length; zeroed > size {
			return errUnsupportedMedia
		}
		if err := zeroFile(f, int64(start), int64(start)+length); err != nil {
			return err
		}
	}
	return nil
}

// The IDs of WebM elements, with their length bits.
const (
	webmHeader   = 0x1A45DFA3
	webmSegment  = 0x18538067
	webmInfo     = 0x1549A966
	webmCluster  = 0x1F43B675
	webmVoid     = 0xEC
	webmDuration = 0x4489
)

// webmKept are the elements that are left alone. The parts of a cluster are
// here too: a recorder that does not know a cluster's length leaves it open,
// and it is then read as part of the segment.
var webmKept = map[uint64]bool{
	webmHeader: true, webmCluster: true, webmDuration: true,
	0x114D9B74: true, 0x1654AE6B: true, 0x1C53BB6B: true, // where things are: SeekHead, Tracks, Cues
	0x2AD7B1: true, 0x4D80: true, 0x5741: true, // in Info: the unit of time, the programs that wrote the file (required)
	0xE7: true, 0xA3: true, 0xA0: true, 0xAB: true, // Timestamp, SimpleBlock, BlockGroup, PrevSize
}

// stripWebM blanks tags, attachments, chapters, title and date. Tools that
// convert a phone's video copy its place into the tags.
func stripWebM(f *os.File, size int64) error {
	elements := 0
	for pos := int64(0); pos < size; {
		if elements++; elements > maxWebMElements {
			return errUnsupportedMedia
		}
		var head [12]byte // an ID takes up to 4 bytes, a length up to 8
		n, err := f.ReadAt(head[:], pos)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		idLen := bits.LeadingZeros8(head[0]) + 1
		if idLen > 4 || idLen >= n {
			return f.Truncate(pos) // not an element, and nothing after it can be found
		}
		sizeLen := bits.LeadingZeros8(head[idLen]) + 1
		if sizeLen > 8 || idLen+sizeLen > n {
			return f.Truncate(pos)
		}
		var id, length uint64
		for _, b := range head[:idLen] {
			id = id<<8 | uint64(b)
		}
		for _, b := range head[idLen : idLen+sizeLen] {
			length = length<<8 | uint64(b)
		}
		unknown := uint64(1)<<(7*sizeLen) - 1
		length &= unknown
		body := pos + int64(idLen+sizeLen)
		open := length == unknown
		if id == webmSegment || id == webmInfo || id == webmCluster && open {
			pos = body // go on with what is in it
			continue
		}
		end := size
		if !open && length < uint64(size-body) {
			end = body + int64(length)
		}
		if !webmKept[id] {
			if err := voidWebM(f, pos, end); err != nil {
				return err
			}
		}
		pos = end
	}
	return nil
}

// voidWebM turns the bytes from pos up to end, at least two, into an element
// that players skip.
func voidWebM(f *os.File, pos, end int64) error {
	head := []byte{webmVoid, 0}
	if n := end - pos - 2; n < 127 {
		head[1] = 0x80 | byte(n)
	} else {
		head = binary.BigEndian.AppendUint64(head[:1], 1<<56|uint64(end-pos-9))
	}
	if _, err := f.WriteAt(head, pos); err != nil {
		return err
	}
	return zeroFile(f, pos+int64(len(head)), end)
}
