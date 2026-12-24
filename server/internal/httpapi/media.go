package httpapi

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"cozycast/internal/hub"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxAvatarBytes = 5 << 20
	// Allow bounded multipart headers and fields in addition to the file cap.
	multipartOverhead = 64 << 10
	uploadPattern     = ".upload-*" // temporary files
	avatarImageError  = "Use a PNG, JPEG, GIF or WebP image."
	heavyImageError   = "Progressive JPEG and 16-bit PNG images may have at most 26 megapixels. Make the picture smaller, or save it as a standard JPEG."

	maxPixels      = 40_000_000
	maxHeavyPixels = 26_000_000 // of an image that is heavy (see heavyImage): what cameras commonly have
)

var mediaNameRe = regexp.MustCompile(`^[0-9a-f]{32,64}\.(png|jpg|jpeg|gif|webp|mp4|webm)$`)

var mediaContentTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp",
	".mp4": "video/mp4", ".webm": "video/webm",
}

var (
	errUnsupportedMedia = errors.New("unsupported media")
	errHeavyImage       = errors.New("too many pixels for this kind of image")
)

// maxGIFPixels caps the pixels of all frames of a chat GIF together:
// validating it keeps every frame in memory, one byte per pixel.
var maxGIFPixels int64 = 100_000_000

// decodeSlots bounds how many uploads are decoded at once. Within the pixel
// limits one decode needs up to about 420 MB (640 MB for a progressive JPEG in
// print colours, CMYK), and several in a row were measured at 720 MB, before
// the memory of the last is collected. The server is meant to do with 1200 MB.
var decodeSlots = make(chan struct{}, 1)

// readUpload streams one multipart file to disk. The body and the file have
// separate caps so multipart overhead cannot lower the advertised file limit.
// The caller closes and removes the temporary file, including on validation failure.
func (s *Server) readUpload(w http.ResponseWriter, r *http.Request, dir, field string, limit int64) *os.File {
	r.Body = http.MaxBytesReader(w, r.Body, limit+multipartOverhead)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid upload.")
		return nil
	}
	f, err := os.CreateTemp(filepath.Join(s.mediaDir, dir), uploadPattern)
	if err != nil {
		s.internalError(w, r, err)
		return nil
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	found := false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			s.uploadError(w, r, err)
			return nil
		}
		if part.FormName() == field {
			if found {
				writeError(w, http.StatusBadRequest, "Invalid upload.")
				return nil
			}
			found = true
			n, err := io.Copy(f, io.LimitReader(part, limit+1))
			if n > limit {
				writeError(w, http.StatusRequestEntityTooLarge, "File is too large.")
				return nil
			}
			if err != nil {
				s.uploadError(w, r, err)
				return nil
			}
		} else if _, err := io.Copy(io.Discard, part); err != nil {
			s.uploadError(w, r, err)
			return nil
		}
	}
	// Enforce the request cap even if data follows the final multipart boundary.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		s.uploadError(w, r, err)
		return nil
	}
	if !found {
		writeError(w, http.StatusBadRequest, "Invalid upload.")
		return nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		s.internalError(w, r, err)
		return nil
	}
	ok = true
	return f
}

func (s *Server) uploadError(w http.ResponseWriter, r *http.Request, err error) {
	var tooBig *http.MaxBytesError
	var fileError *os.PathError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, "File is too large.")
	case errors.As(err, &fileError):
		s.internalError(w, r, err)
	default:
		writeError(w, http.StatusBadRequest, "Invalid upload.")
	}
}

// decodeUpload checks dimensions before allocating pixels. Avatars use only
// the first GIF frame; chat validates every frame and keeps the file, without
// its metadata (stripUpload).
func decodeUpload(f *os.File, allFrames bool) (image.Image, string, error) {
	decodeSlots <- struct{}{}
	defer func() { <-decodeSlots }()
	return decodeImage(f, allFrames)
}

// decodeImage is decodeUpload for a caller that holds the decode slot.
func decodeImage(f *os.File, allFrames bool) (image.Image, string, error) {
	cfg, format, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8000 || cfg.Height > 8000 || cfg.Width*cfg.Height > maxPixels {
		return nil, "", errUnsupportedMedia
	}
	ext := map[string]string{"png": "png", "jpeg": "jpg", "gif": "gif", "webp": "webp"}[format]
	if ext == "" {
		return nil, "", errUnsupportedMedia
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	if cfg.Width*cfg.Height > maxHeavyPixels && heavyImage(f, format, cfg.ColorModel) {
		return nil, "", errHeavyImage
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	if format == "gif" && allFrames {
		if pixels, err := gifFramePixels(f, maxGIFPixels); err != nil || pixels > maxGIFPixels {
			return nil, "", errUnsupportedMedia
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, "", err
		}
		animation, err := gif.DecodeAll(f)
		if err != nil {
			return nil, "", errUnsupportedMedia
		}
		return animation.Image[0], ext, nil
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, "", errUnsupportedMedia
	}
	return img, ext, nil
}

// heavyImage reports whether an image needs several times the memory of an
// ordinary one of its size: the decoder keeps all of a progressive JPEG's
// coefficients, and 8 bytes for each pixel of a 16-bit PNG.
func heavyImage(r io.Reader, format string, model color.Model) bool {
	switch format {
	case "jpeg":
		return !sequentialJPEG(r)
	case "png":
		return model == color.NRGBA64Model || model == color.RGBA64Model || model == color.Gray16Model
	}
	return false
}

// sequentialJPEG reports whether a JPEG is certainly not progressive. It
// knows only well-formed files: Go's decoder forgives more, and a file that
// the two read differently must not pass as sequential.
func sequentialJPEG(r io.Reader) bool {
	br := bufio.NewReader(r)
	if _, err := br.Discard(2); err != nil { // start of image
		return false
	}
	for {
		b, err := br.ReadByte()
		if err != nil || b != 0xFF {
			return false
		}
		for b == 0xFF { // fill bytes, then the marker
			if b, err = br.ReadByte(); err != nil {
				return false
			}
		}
		if b == 0xC0 || b == 0xC1 {
			return true
		}
		if b != 0xC4 && b != 0xDB && b != 0xDD && b != 0xFE && b&0xF0 != 0xE0 {
			return false // not a table, a comment or application data
		}
		var length [2]byte
		if _, err := io.ReadFull(br, length[:]); err != nil {
			return false
		}
		n := int(binary.BigEndian.Uint16(length[:]))
		if n < 2 {
			return false
		}
		if _, err := br.Discard(n - 2); err != nil {
			return false
		}
	}
}

// gifFramePixels adds up the pixels of every frame of a GIF by walking its
// blocks, without decoding any. It stops once the sum is over limit. What Go's
// decoder would read differently is refused: frames could hide in it.
func gifFramePixels(r io.Reader, limit int64) (int64, error) {
	br := bufio.NewReader(r)
	skip := func(n int) error {
		_, err := br.Discard(n)
		return err
	}
	// A colour table follows when the top bit of the flags is set.
	skipColorTable := func(flags byte) error {
		if flags&0x80 == 0 {
			return nil
		}
		return skip(3 << (1 + flags&7))
	}
	skipSubBlocks := func() error {
		for {
			n, err := br.ReadByte()
			if err != nil || n == 0 {
				return err
			}
			if err := skip(int(n)); err != nil {
				return err
			}
		}
	}

	var b [13]byte // header and logical screen descriptor
	if _, err := io.ReadFull(br, b[:]); err != nil {
		return 0, err
	}
	if err := skipColorTable(b[10]); err != nil {
		return 0, err
	}
	var total int64
	for {
		block, err := br.ReadByte()
		if err != nil {
			return 0, err
		}
		switch block {
		case 0x3B: // trailer
			return total, nil
		case 0x21: // extension: a label, then data
			label, err := br.ReadByte()
			if err != nil {
				return 0, err
			}
			size, err := br.Peek(1)
			if err != nil {
				return 0, err
			}
			// Go takes 13 bytes of plain text, whatever its size says, and
			// reads on after an application's name of no length.
			if label == 0x01 || label == 0xFF && size[0] == 0 {
				return 0, errUnsupportedMedia
			}
		case 0x2C: // image: position, size, flags, colour table, LZW code size, then data
			if _, err := io.ReadFull(br, b[:9]); err != nil {
				return 0, err
			}
			total += int64(binary.LittleEndian.Uint16(b[4:])) * int64(binary.LittleEndian.Uint16(b[6:]))
			if total > limit {
				return total, nil
			}
			if err := skipColorTable(b[8]); err != nil {
				return 0, err
			}
			if err := skip(1); err != nil {
				return 0, err
			}
		default:
			return 0, errUnsupportedMedia
		}
		if err := skipSubBlocks(); err != nil {
			return 0, err
		}
	}
}

func randomMediaName(ext string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]) + "." + ext, nil
}

// decodeAvatar cuts the middle out of an uploaded image and scales it to an
// avatar. It holds the decode slot throughout: until it is scaled, the image
// is in memory at full size.
func decodeAvatar(f *os.File) (*image.NRGBA, error) {
	decodeSlots <- struct{}{}
	defer func() { <-decodeSlots }()
	img, _, err := decodeImage(f, false)
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	x, y := bounds.Min.X+(bounds.Dx()-side)/2, bounds.Min.Y+(bounds.Dy()-side)/2
	avatar := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	draw.CatmullRom.Scale(avatar, avatar.Bounds(), img, image.Rect(x, y, x+side, y+side), draw.Src, nil)
	return avatar, nil
}

func (s *Server) uploadAvatar(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	f := s.readUpload(w, r, "avatars", "avatar", maxAvatarBytes)
	if f == nil {
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	avatar, err := decodeAvatar(f)
	if errors.Is(err, errUnsupportedMedia) {
		writeError(w, http.StatusUnsupportedMediaType, avatarImageError)
		return
	}
	if errors.Is(err, errHeavyImage) {
		writeError(w, http.StatusUnsupportedMediaType, heavyImageError)
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	name, err := randomMediaName("png")
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	out, err := os.OpenFile(filepath.Join(s.mediaDir, "avatars", name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	encodeErr := png.Encode(out, avatar)
	closeErr := out.Close()
	if err := errors.Join(encodeErr, closeErr); err != nil {
		s.removeMediaFile("avatars", name)
		s.internalError(w, r, err)
		return
	}
	if !s.saveAvatar(w, r, u.ID, name) {
		s.removeAvatarFile(context.WithoutCancel(r.Context()), name)
	}
}

func (s *Server) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	s.saveAvatar(w, r, u.ID, "")
}

func (s *Server) saveAvatar(w http.ResponseWriter, r *http.Request, id int64, name string) bool {
	s.avatarMu.Lock()
	defer s.avatarMu.Unlock()
	// Finish even if the browser disconnects midway: a file would be left over.
	ctx := context.WithoutCancel(r.Context())
	// Re-read under the lock so concurrent replacements remove the latest file.
	u, err := s.store.UserByID(ctx, id)
	if err == nil {
		err = s.store.UpdateAvatar(ctx, id, name)
	}
	if err != nil {
		s.internalError(w, r, err)
		return false
	}
	s.removeAvatarFile(ctx, u.Avatar)
	u.Avatar = name
	s.hub.UserChanged(ctx, id)
	writeJSON(w, http.StatusOK, map[string]any{"user": toMe(u)})
	return true
}

// removeAvatarFile deletes an avatar once its last account reference is gone.
func (s *Server) removeAvatarFile(ctx context.Context, name string) {
	if name == "" {
		return
	}
	used, err := s.store.AvatarReferenced(ctx, name)
	if err != nil {
		s.log.Warn("check avatar references", "err", err)
		return
	}
	if !used {
		s.removeMediaFile("avatars", name)
	}
}

// sweepUploads deletes the temporary files of uploads that a crash cut short.
// None takes an hour (uploadBodyTimeout), so no running upload loses its file,
// not even one of another server on the same directory.
func (s *Server) sweepUploads() {
	if s.mediaDir == "" {
		return
	}
	for _, dir := range []string{"chat", "avatars"} {
		files, _ := filepath.Glob(filepath.Join(s.mediaDir, dir, uploadPattern))
		for _, name := range files {
			if info, err := os.Lstat(name); err == nil && time.Since(info.ModTime()) > time.Hour {
				s.removeMediaFile(dir, filepath.Base(name))
			}
		}
	}
}

func (s *Server) removeMediaFile(dir, name string) {
	// Stored names may predate the current naming scheme; still require a
	// single filename so cleanup can never escape its media directory.
	if s.mediaDir == "" || name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return
	}
	if err := os.Remove(filepath.Join(s.mediaDir, dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("remove media", "dir", dir, "err", err)
	}
}

func (s *Server) mediaPostError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, hub.ErrNotPresent):
		writeError(w, http.StatusForbidden, "Join the room first.")
	case errors.Is(err, hub.ErrNotAllowed):
		writeError(w, http.StatusForbidden, "You are not allowed to post images.")
	case errors.Is(err, hub.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "You are sending messages too fast.")
	default:
		s.internalError(w, r, err)
	}
}

func (s *Server) uploadChatMedia(w http.ResponseWriter, r *http.Request) {
	rm := s.hub.Room(r.PathValue("room"))
	if rm == nil {
		writeError(w, http.StatusNotFound, "Unknown room.")
		return
	}
	id, err := s.auth.Identify(w, r)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if err := rm.CanPostMedia(id.Key()); err != nil {
		s.mediaPostError(w, r, err)
		return
	}
	f := s.readUpload(w, r, "chat", "file", s.maxUploadBytes)
	if f == nil {
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	var header [12]byte
	n, err := f.Read(header[:])
	if err != nil && !errors.Is(err, io.EOF) {
		s.internalError(w, r, err)
		return
	}
	typ, ext := "video", ""
	switch {
	case n >= 8 && string(header[4:8]) == "ftyp":
		ext = "mp4"
	case n >= 4 && string(header[:4]) == "\x1a\x45\xdf\xa3":
		ext = "webm"
	default:
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			s.internalError(w, r, err)
			return
		}
		_, ext, err = decodeUpload(f, true)
		if err == nil {
			err = stripUpload(f, ext)
		}
		if errors.Is(err, errUnsupportedMedia) {
			writeError(w, http.StatusUnsupportedMediaType, "Unsupported file type.")
			return
		}
		if errors.Is(err, errHeavyImage) {
			writeError(w, http.StatusUnsupportedMediaType, heavyImageError)
			return
		}
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		typ = "image"
	}
	if typ == "video" {
		err := stripVideo(f, ext)
		if errors.Is(err, errUnsupportedMedia) {
			writeError(w, http.StatusUnsupportedMediaType, "Unsupported file type.")
			return
		}
		if err != nil {
			s.internalError(w, r, err)
			return
		}
	}
	name, err := randomMediaName(ext)
	if err == nil {
		err = f.Chmod(0o640)
	}
	if err == nil {
		err = f.Close()
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(s.mediaDir, "chat", name))
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if err := rm.PostMedia(r.Context(), id.Key(), typ, name); err != nil {
		s.removeMediaFile("chat", name)
		s.mediaPostError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) serveAvatar(w http.ResponseWriter, r *http.Request) {
	s.serveMedia(w, r, "avatars", "public, max-age=31536000, immutable")
}

func (s *Server) serveChatMedia(w http.ResponseWriter, r *http.Request) {
	s.serveMedia(w, r, "chat", "private, max-age=3600")
}

// Reject malformed media paths before ServeMux redirects cleaned paths,
// so traversal attempts cannot redirect to another directory or the web UI.
func validateMediaPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/media/") {
			parts := strings.Split(r.URL.Path, "/")
			if len(parts) != 4 || (parts[2] != "avatars" && parts[2] != "chat") || !mediaNameRe.MatchString(parts[3]) {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request, dir, cache string) {
	name := r.PathValue("file")
	if s.mediaDir == "" || !mediaNameRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.mediaDir, dir, name))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mediaContentTypes[filepath.Ext(name)])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, name, info.ModTime(), f)
}
