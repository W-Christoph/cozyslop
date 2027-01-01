package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"cozycast/internal/store"
)

const (
	maxChatRunes     = 4096
	maxAnonChatRunes = 250
	typingThrottle   = time.Second
)

// Handle processes one message from a tab.
func (r *Room) Handle(ctx context.Context, c *Client, msg ClientMsg) {
	r.mu.Lock()
	_, present := r.clients[c.ID]
	key, anonymous := c.m.key, c.m.user == nil
	r.mu.Unlock()
	if !present {
		return // kicked; its socket is closing
	}
	// Typing, presence and edits reach the whole room too, so everything a
	// person sends counts here; new chat messages have a tighter limit.
	if !r.inbound.Allow(key) || (anonymous && (!r.inboundIP.Allow(c.ip) || (msg.Type == "chat_send" && !r.chatIP.Allow(c.ip)))) {
		c.send(errorMsg{Type: "error", Message: "You are sending messages too fast.", Ref: msg.Ref})
		return
	}

	var err error
	switch msg.Type {
	case "chat_send":
		err = r.sendChat(ctx, c, msg.Body)
		if err == nil && msg.Ref != 0 {
			c.send(chatSentMsg{Type: "chat_sent", Ref: msg.Ref})
		}
	case "chat_edit":
		err = r.editChat(ctx, c, msg.ID, msg.Body)
	case "chat_delete":
		err = r.deleteChat(ctx, c, msg.ID)
	case "typing":
		r.typing(c, msg.Typing)
	case "activity":
		r.setPresence(c, func() { c.active = msg.Active })
	case "muted":
		r.setPresence(c, func() {
			c.muted, c.paused, c.listening = msg.Muted, msg.Muted && msg.Paused, !msg.Muted && msg.Listening
		})
	case "watching":
		// For the watchlog only: nobody else is told.
		r.mu.Lock()
		c.watching = msg.Watching
		r.mu.Unlock()
	case "whisper":
		err = r.whisper(c, msg.To, msg.Body)
	// What asks the desktop runs on its own: the desktop may be slow to
	// answer or gone, and the tab's next messages (chat) must not wait.
	case "remote_reset":
		if !r.isAdmin(c) {
			err = ErrNotAllowed
			break
		}
		go func() { r.report(c, msg, r.neko.ResetControl(ctx)) }()
		return
	case "neko_token":
		go r.SendNekoToken(ctx, c)
		return
	case "preview":
		go r.sendPreview(ctx, c)
		return
	case "restart":
		err = r.Restart(c)
	case "vpn":
		go func() { r.report(c, msg, r.switchVPN(ctx, c, msg.Choice)) }()
		return
	case "vpn_servers":
		err = r.listVPNServers(ctx, c, msg.Choice)
	case "vpn_test":
		go func() { r.report(c, msg, r.testVPNs(ctx, c, msg.Choice)) }()
		return
	case "vpn_check":
		go func() { r.report(c, msg, r.checkVPN(ctx, c)) }()
		return
	case "file_delete", "file_play":
		go r.fileAction(ctx, c, strings.TrimPrefix(msg.Type, "file_"), msg.Name)
		return
	case "watch_answer", "watch_earlier", "watch_episode":
		err = r.editProposal(ctx, c, msg)
	case "watch_mark":
		err = r.markPlaying(c, msg.Mark)
	case "watch_anime":
		go func() { r.report(c, msg, r.changeProposalShow(ctx, c, msg.ID, msg.AnimeID)) }()
		return
	case "watch_link":
		go func() { r.report(c, msg, r.linkPlaying(ctx, c, msg.AnimeID)) }()
		return
	case "watch_site":
		go func() { r.report(c, msg, r.answerPlayingSite(ctx, c, msg.Checked)) }()
		return
	case "watch_open":
		go func() { r.report(c, msg, r.openEpisode(ctx, c, msg.AnimeID, msg.Episode)) }()
		return
	default:
		c.send(errorMsg{Type: "error", Message: "Unknown message type."})
		return
	}
	r.report(c, msg, err)
}

// report tells the tab why its message msg failed, if it did.
func (r *Room) report(c *Client, msg ClientMsg, err error) {
	fail := func(text string) { c.send(errorMsg{Type: "error", Message: text, Ref: msg.Ref}) }
	var userErr *userError
	switch {
	case err == nil:
	case errors.As(err, &userErr):
		fail(userErr.msg)
	case errors.Is(err, ErrRateLimited):
		fail("You are sending messages too fast.")
	case errors.Is(err, ErrNotAllowed):
		fail("You are not allowed to do that.")
	default:
		r.log.Error("handle message", "type", msg.Type, "err", err)
		fail("Something went wrong.")
	}
}

// userError is a failure explained to the user as-is.
type userError struct{ msg string }

func (e *userError) Error() string { return e.msg }

// SendNekoToken issues the tab a neko token (on join, and whenever its neko
// connection was rejected, e.g. after the room container restarted).
func (r *Room) SendNekoToken(ctx context.Context, c *Client) {
	// One request per tab at a time: its answer is also the answer to the
	// ones that arrive while it waits for the desktop.
	r.mu.Lock()
	if c.tokenBusy {
		r.mu.Unlock()
		return
	}
	c.tokenBusy = true
	lost := r.lost
	r.mu.Unlock()
	msg := r.nekoTokenAnswer(ctx, c, lost)
	r.mu.Lock()
	c.tokenBusy = false
	r.mu.Unlock()
	if msg != nil {
		c.send(msg)
	}
}

// nekoTokenAnswer is what a tab that asked for a neko token is sent; nil
// if nothing (it left, or the room was removed).
func (r *Room) nekoTokenAnswer(ctx context.Context, c *Client, lost <-chan struct{}) any {
	// A desktop that just went away is not asked: it would answer after
	// its timeouts at best. The request waits until it is back or the tabs
	// were told it is offline.
	if lost != nil {
		select {
		case <-lost:
		case <-r.removed.Done():
			return nil
		case <-ctx.Done():
			return nil
		}
	}
	// An offline desktop cannot issue one; the tab asks again on "online".
	r.mu.Lock()
	offline := r.offline
	r.mu.Unlock()
	if offline {
		return desktopMsg{Type: "desktop", State: "offline"}
	}
	token, err := r.NekoToken(ctx, c)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, ErrNotPresent) {
			r.log.Error("issue neko token", "err", err)
			return nekoUnavailableMsg{Type: "neko_unavailable", Message: "The room's desktop is not reachable right now."}
		}
		return nil
	}
	return nekoMsg{Type: "neko", Token: token, Path: "/neko/" + r.Name}
}

// ---- chat -----------------------------------------------------------------

func (r *Room) checkChatBody(c *Client, body string) (string, error) {
	body = strings.Trim(body, "\r\n")
	if strings.TrimSpace(body) == "" {
		return "", &userError{"Message is empty."}
	}
	r.mu.Lock()
	anonymous := c.m.user == nil
	r.mu.Unlock()
	limit := maxChatRunes
	if anonymous {
		limit = maxAnonChatRunes
	}
	if utf8.RuneCountInString(body) > limit {
		return "", &userError{"Message is too long."}
	}
	return body, nil
}

func (r *Room) sendChat(ctx context.Context, c *Client, body string) error {
	body, err := r.checkChatBody(c, body)
	if err != nil {
		return err
	}
	return r.post(ctx, c.m.key, "text", body, "")
}

// CanPostMedia checks presence, image rights and the chat rate limit before
// an upload is read, consuming one chat token.
// PostMedia checks them again once the upload is ready.
func (r *Room) CanPostMedia(key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.members[key]
	if m == nil {
		return ErrNotPresent
	}
	if !m.rights.Image {
		return ErrNotAllowed
	}
	return r.chatRateLocked(m)
}

// PostMedia adds an uploaded image or video to the chat on behalf of the
// person with the given identity key. They must be in the room with the
// image right. Call CanPostMedia before reading the upload.
func (r *Room) PostMedia(ctx context.Context, key, typ, file string) error {
	return r.post(ctx, key, typ, "", file)
}

func (r *Room) post(ctx context.Context, key, typ, body, media string) error {
	r.chatMu.Lock()
	defer r.chatMu.Unlock()
	msg, err := r.newChat(key, typ, body, media)
	if err != nil {
		return err
	}
	// Stored and broadcast under chatMu, so every tab sees messages in id
	// order and joins cannot miss one (see Join).
	if err := r.hub.store.InsertChat(ctx, msg); err != nil {
		return err
	}
	r.mu.Lock()
	r.broadcastLocked(chatMsg{Type: "chat", Message: r.toChat([]store.ChatMessage{*msg})[0]}, nil)
	r.mu.Unlock()
	return nil
}

// newChat checks that key may post and makes the message, as its author
// is now.
func (r *Room) newChat(key, typ, body, media string) (*store.ChatMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.members[key]
	if m == nil {
		return nil, ErrNotPresent
	}

	if (typ == "image" || typ == "video") && !m.rights.Image {
		return nil, ErrNotAllowed
	}

	if typ == "text" {
		if err := r.chatRateLocked(m); err != nil {
			return nil, err
		}
	}

	u := r.userLocked(m)
	msg := &store.ChatMessage{
		Room:      r.Name,
		Identity:  m.key,
		Nickname:  u.Nickname,
		NameColor: u.NameColor,
		Anonymous: u.Anonymous,
		Type:      typ,
		Body:      body,
		Media:     media,
	}
	if m.user != nil {
		msg.UserID = &m.user.ID
		msg.Avatar = m.user.Avatar
	}
	return msg, nil
}

func (r *Room) chatRateLocked(m *member) error {
	limiter := r.chatUser
	if m.user == nil {
		limiter = r.chatAnon
	}
	if !limiter.Allow(m.key) {
		return ErrRateLimited
	}
	return nil
}

func (r *Room) editChat(ctx context.Context, c *Client, id int64, body string) error {
	body, err := r.checkChatBody(c, body)
	if err != nil {
		return err
	}
	r.chatMu.Lock()
	defer r.chatMu.Unlock()
	r.mu.Lock()
	author := c.m.key
	r.mu.Unlock()
	// Only the author edits, and only text.
	err = r.hub.store.EditChat(ctx, r.Name, id, author, body)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotAllowed
	}
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.broadcastLocked(chatEditedMsg{Type: "chat_edited", ID: id, Body: body}, nil)
	r.mu.Unlock()
	return nil
}

func (r *Room) deleteChat(ctx context.Context, c *Client, id int64) error {
	r.chatMu.Lock()
	defer r.chatMu.Unlock()
	r.mu.Lock()
	author := c.m.key
	if c.m.rights.Admin {
		author = "" // admins delete anyone's messages
	}
	r.mu.Unlock()
	media, err := r.hub.store.DeleteChat(ctx, r.Name, id, author)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotAllowed
	}
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.broadcastLocked(chatDeletedMsg{Type: "chat_deleted", ID: id}, nil)
	r.mu.Unlock()
	r.hub.removeMedia([]string{media})
	return nil
}

// whisper sends a private message from an admin to one person. It is not
// stored.
func (r *Room) whisper(c *Client, to, body string) error {
	if !r.isAdmin(c) {
		return ErrNotAllowed
	}
	body, err := r.checkChatBody(c, body)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	target := r.members[to]
	if target == nil {
		return &userError{"That user is not in the room anymore."}
	}
	msg := chatMsg{Type: "chat", Message: ChatMessage{
		ID:        -r.whisperID.Add(1), // negative: never collides with stored ids
		Author:    c.m.key,
		Nickname:  "Mod Whisper",
		NameColor: "#fff",
		AvatarURL: r.userLocked(c.m).AvatarURL,
		Type:      "whisper",
		Body:      body,
		Time:      time.Now().UnixMilli(),
	}}
	for _, tc := range target.clients {
		tc.send(msg)
	}
	if target != c.m {
		for _, sc := range c.m.clients {
			sc.send(msg)
		}
	}
	return nil
}

func (r *Room) toChat(msgs []store.ChatMessage) []ChatMessage {
	out := make([]ChatMessage, len(msgs))
	for i, m := range msgs {
		out[i] = ChatMessage{
			ID:        m.ID,
			Author:    m.Identity,
			Nickname:  m.Nickname,
			NameColor: m.NameColor,
			AvatarURL: avatarURL(&store.User{Avatar: m.Avatar}),
			Anonymous: m.Anonymous,
			Type:      m.Type,
			Body:      m.Body,
			Edited:    m.Edited,
			Time:      m.CreatedAtMs,
		}
		if m.Anonymous {
			out[i].AvatarURL = "/png/default_avatar_on_alpha.png"
		}
		if m.Media != "" {
			out[i].MediaURL = "/media/chat/" + m.Media
		}
	}
	return out
}

// ---- presence -------------------------------------------------------------

func (r *Room) typing(c *Client, typing bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if typing && now.Sub(c.typing) < typingThrottle {
		return
	}
	c.typing = now
	r.broadcastLocked(typingMsg{Type: "typing", Key: c.m.key, Typing: typing}, c.m)
}

// setPresence applies a change to one tab's activity or mute state and
// announces the person's combined state if it changed.
func (r *Room) setPresence(c *Client, change func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	before := r.userLocked(c.m)
	change()
	after := r.userLocked(c.m)
	if after != before {
		r.broadcastLocked(userMsg{Type: "user_updated", User: after}, nil)
	}
}

func (r *Room) isAdmin(c *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return c.m.rights.Admin
}

// restartCooldown is how often trusted users may restart a room; admins may
// restart it any time.
const restartCooldown = time.Hour

// restarter restarts the room's container: through Docker where the server
// controls it, otherwise by asking the room itself (worker/hibernate.py), if
// that is enabled. nil = neither.
func (r *Room) restarter() func(context.Context) error {
	if r.restart != nil {
		return r.restart
	}
	if r.hub.RoomRestart && r.hibernateURL != "" {
		return func(ctx context.Context) error { return r.desktopPrograms(ctx, "restart") }
	}
	return nil
}

// Restart restarts the room's container on behalf of a tab, if that is
// enabled and the tab's person may do it.
func (r *Room) Restart(c *Client) error {
	restart := r.restarter()
	if restart == nil {
		return &userError{"Restarting is not enabled on this server."}
	}
	r.mu.Lock()
	rt := c.m.rights
	if !rt.Admin && !rt.Trusted {
		r.mu.Unlock()
		return ErrNotAllowed
	}
	if wait := time.Until(r.lastRestart.Add(restartCooldown)); !rt.Admin && wait > 0 {
		r.mu.Unlock()
		return &userError{fmt.Sprintf("The room was restarted recently. Try again in %d minutes.", int(wait.Minutes())+1)}
	}
	r.lastRestart = time.Now()
	r.broadcastLocked(restartingMsg{Type: "restarting", By: r.userLocked(c.m).Nickname}, nil)
	r.mu.Unlock()

	r.log.Info("restarting room")
	// The restart outlives the request: the requester's socket may close
	// while the desktop goes down.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := restart(ctx); err != nil {
			r.log.Error("restart room", "err", err)
		}
	}()
	return nil
}
