package httpapi

import (
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"cozycast/internal/rights"
	"cozycast/internal/store"
)

const inviteTakenError = "You can no longer enter this room with this invite. Ask an admin for access."

type inviteView struct {
	*store.Invite
	Valid bool   `json:"valid"`
	Path  string `json:"path"`
}

func toInviteView(i *store.Invite, now int64) inviteView {
	path := "/invite/" + i.Code
	if i.Temporary {
		path = "/access/" + i.Code
	}
	return inviteView{Invite: i, Valid: i.Valid(now), Path: path}
}

func (s *Server) adminCreateInvite(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	var req struct {
		Room             string `json:"room"`
		Temporary        bool   `json:"temporary"`
		Name             string `json:"name"`
		Remote           bool   `json:"remote"`
		Image            bool   `json:"image"`
		Upload           bool   `json:"upload"`
		MaxUses          *int   `json:"maxUses"`
		ExpiresInMinutes *int64 `json:"expiresInMinutes"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.hub.Room(req.Room) == nil {
		writeError(w, http.StatusNotFound, "Unknown room.")
		return
	}
	if utf8.RuneCountInString(req.Name) > 64 {
		writeError(w, http.StatusBadRequest, "Invite names are at most 64 characters.")
		return
	}
	if req.MaxUses != nil && *req.MaxUses < 1 {
		writeError(w, http.StatusBadRequest, "Maximum uses must be at least 1.")
		return
	}
	now := time.Now().Unix()
	if req.ExpiresInMinutes != nil && (*req.ExpiresInMinutes < 1 || *req.ExpiresInMinutes > (1<<63-1-now)/60) {
		writeError(w, http.StatusBadRequest, "Expiry minutes must be a positive number.")
		return
	}
	i := &store.Invite{Room: req.Room, Temporary: req.Temporary, Name: req.Name,
		Remote: req.Remote, Image: req.Image, Upload: req.Upload, MaxUses: req.MaxUses}
	if req.ExpiresInMinutes != nil {
		until := now + *req.ExpiresInMinutes*60
		i.ExpiresAt = &until
	}
	if err := s.store.CreateInvite(r.Context(), i); err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toInviteView(i, now))
}

func (s *Server) adminListInvites(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	invites, err := s.store.ListInvites(r.Context(), r.URL.Query().Get("room"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	list := make([]inviteView, 0, len(invites))
	now := time.Now().Unix()
	for _, i := range invites {
		list = append(list, toInviteView(i, now))
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) adminDeleteInvite(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	err := s.store.DeleteInvite(r.Context(), r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "This invite is invalid or has expired.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) checkInvite(w http.ResponseWriter, r *http.Request) {
	i, err := s.store.Invite(r.Context(), r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "This invite is invalid or has expired.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// Whoever redeemed it already gets in without a use of it, or is told
	// why not.
	used := false
	u, err := s.auth.ReadOnlyUser(r)
	if err == nil && u != nil {
		used, err = s.store.InviteRedeemed(r.Context(), i.Code, u.ID)
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if used {
		if !s.mayEnter(w, r, i.Room, u) {
			return
		}
	} else if !i.Valid(time.Now().Unix()) {
		writeError(w, http.StatusNotFound, "This invite is invalid or has expired.")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Room      string `json:"room"`
		Temporary bool   `json:"temporary"`
		Used      bool   `json:"used"` // by this account, which can still enter
	}{Room: i.Room, Temporary: i.Temporary, Used: used})
}

// mayEnter reports whether someone who redeemed an invite can enter its room
// now, or answers that they cannot: an admin may have taken their access away
// since, or banned them. The stored settings also cover a room that is
// removed at the moment.
func (s *Server) mayEnter(w http.ResponseWriter, r *http.Request, room string, u *store.User) bool {
	in := rights.Input{User: u, Now: time.Now().Unix()}
	var err error
	if in.Room, err = s.store.RoomSettings(r.Context(), room); err == nil {
		in.Perm, err = s.store.Permission(r.Context(), room, u.ID)
	}
	if err != nil {
		s.internalError(w, r, err)
		return false
	}
	if rights.Admit(in) != nil {
		writeError(w, http.StatusForbidden, inviteTakenError)
		return false
	}
	return true
}

func (s *Server) redeemInvite(w http.ResponseWriter, r *http.Request) {
	u := s.requireUser(w, r)
	if u == nil {
		return
	}
	i, err := s.store.RedeemInvite(r.Context(), r.PathValue("code"), u.ID)
	if errors.Is(err, store.ErrInvalidInvite) {
		writeError(w, http.StatusNotFound, "This invite is invalid or has expired.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.hub.PermissionsChanged(r.Context(), i.Room, u.ID)
	if !s.mayEnter(w, r, i.Room, u) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
