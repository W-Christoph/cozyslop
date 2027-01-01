package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"

	"cozycast/internal/store"
	"cozycast/internal/vpn"
)

// VPNs rooms can be switched to (internal/vpn). Admins manage them; who may
// use a room's remote switches it, over the room's WebSocket. A config's
// private key goes in and never comes out again.

func (s *Server) requireVPNAdmin(w http.ResponseWriter, r *http.Request) bool {
	if s.requireAdmin(w, r) == nil {
		return false
	}
	if s.vpns == nil {
		writeError(w, http.StatusNotFound, "This server has no VPNs.")
		return false
	}
	return true
}

func (s *Server) vpnError(w http.ResponseWriter, r *http.Request, err error) {
	var bad *vpn.BadRequest
	var used *vpn.InUse
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Message)
	case errors.As(err, &used):
		writeError(w, http.StatusConflict, "In use by "+strings.Join(used.Rooms, ", ")+". Switch the room to another VPN, or to none, first.")
	case errors.Is(err, store.ErrVPNExists):
		writeError(w, http.StatusConflict, "There is a VPN of that name already.")
	case errors.Is(err, vpn.ErrNotFound):
		writeError(w, http.StatusNotFound, "That VPN was removed.")
	default:
		s.internalError(w, r, err)
	}
}

// vpnID is the VPN in the path; 0, which is none, if it is not a number.
func vpnID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func (s *Server) adminListVPNs(w http.ResponseWriter, r *http.Request) {
	if !s.requireVPNAdmin(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vpns": s.vpns.List(), "rooms": s.hub.VPNRooms()})
}

func (s *Server) adminAddVPN(w http.ResponseWriter, r *http.Request) {
	if !s.requireVPNAdmin(w, r) {
		return
	}
	var req struct {
		Name   string `json:"name"`
		Config string `json:"config"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	info, err := s.vpns.Add(context.WithoutCancel(r.Context()), req.Name, req.Config)
	if err != nil {
		s.vpnError(w, r, err)
		return
	}
	s.log.Info("added VPN", "vpn", info.ID)
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) adminRenameVPN(w http.ResponseWriter, r *http.Request) {
	if !s.requireVPNAdmin(w, r) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	info, err := s.vpns.Rename(context.WithoutCancel(r.Context()), vpnID(r), req.Name)
	if err != nil {
		s.vpnError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) adminDeleteVPN(w http.ResponseWriter, r *http.Request) {
	if !s.requireVPNAdmin(w, r) {
		return
	}
	if err := s.vpns.Remove(context.WithoutCancel(r.Context()), vpnID(r), s.hub.VPNRooms()); err != nil {
		s.vpnError(w, r, err)
		return
	}
	s.log.Info("removed VPN", "vpn", vpnID(r))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminTestVPN(w http.ResponseWriter, r *http.Request) {
	if !s.requireVPNAdmin(w, r) {
		return
	}
	res, err := s.vpns.Test(r.Context(), vpnID(r))
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, res)
	case errors.Is(err, vpn.ErrNotFound):
		s.vpnError(w, r, err)
	case errors.Is(err, vpn.ErrNoAnswer):
		writeError(w, http.StatusBadGateway, "The VPN's server does not answer. The config may have expired, or the key was removed from the account.")
	default:
		writeError(w, http.StatusBadGateway, "The VPN connects, but websites do not load through it.")
	}
}

const (
	maxZip       = 4 << 20
	maxZipFiles  = 2000
	maxVPNConfig = 16 << 10
)

// adminReadVPNZip lists the configs in a ZIP archive, as Mullvad offers all
// its servers, for the admin to pick from. Nothing is saved.
func (s *Server) adminReadVPNZip(w http.ResponseWriter, r *http.Request) {
	if !s.requireVPNAdmin(w, r) {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxZip))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "The ZIP file is too large.")
		return
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "This is not a ZIP file.")
		return
	}
	type config struct {
		Name   string `json:"name"`
		Config string `json:"config"`
	}
	list := []config{}
	for _, f := range archive.File {
		name := path.Base(f.Name)
		if f.FileInfo().IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(path.Ext(name), ".conf") {
			continue
		}
		if len(list) == maxZipFiles {
			break
		}
		text, err := readZipped(f)
		if err != nil {
			writeError(w, http.StatusBadRequest, name+" in the ZIP file cannot be read.")
			return
		}
		list = append(list, config{strings.TrimSuffix(name, path.Ext(name)), text})
	}
	if len(list) == 0 {
		writeError(w, http.StatusBadRequest, "There are no .conf files in this ZIP file.")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func readZipped(f *zip.File) (string, error) {
	in, err := f.Open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, maxVPNConfig+1))
	if err == nil && len(data) > maxVPNConfig {
		err = errors.New("too large for a config")
	}
	return string(data), err
}
