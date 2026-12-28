package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Discord's desktop app has a local connection (RPC). Voice access works for
// the owner of a Discord developer app, which the user makes once.
// Screen share commands are not in Discord's public docs, so they are optional.

const redirectURI = "http://127.0.0.1"

var tokenURL = "https://discord.com/api/oauth2/token"

type rpcMsg struct {
	Cmd   string          `json:"cmd"`
	Evt   string          `json:"evt"`
	Nonce string          `json:"nonce"`
	Data  json.RawMessage `json:"data"`
}

type rpc struct {
	p    io.ReadWriteCloser
	wmu  sync.Mutex
	mu   sync.Mutex
	wait map[string]chan rpcMsg
	dead chan struct{}
	n    int
	me   string        // the user's own id
	look chan struct{} // see lookAgain
}

func (r *rpc) write(op uint32, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := make([]byte, 8, 8+len(b))
	binary.LittleEndian.PutUint32(h, op)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(b)))
	r.wmu.Lock()
	defer r.wmu.Unlock()
	_, err = r.p.Write(append(h, b...))
	return err
}

func (r *rpc) read() (uint32, []byte, error) {
	h := make([]byte, 8)
	if _, err := io.ReadFull(r.p, h); err != nil {
		return 0, nil, err
	}
	n := binary.LittleEndian.Uint32(h[4:])
	if n > 16<<20 {
		return 0, nil, errors.New("answer too long")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r.p, b)
	return binary.LittleEndian.Uint32(h), b, err
}

func (r *rpc) loop(ready chan<- error) {
	first := true
	defer close(r.dead)
	for {
		op, b, err := r.read()
		if err != nil {
			if first {
				ready <- err
			}
			return
		}
		switch op {
		case 3:
			r.write(4, json.RawMessage(b))
			continue
		case 2:
			var e struct{ Message string }
			json.Unmarshal(b, &e)
			logf("Discord closed the connection: %s", e.Message)
			if first {
				ready <- errors.New(e.Message)
			}
			return
		}
		var m rpcMsg
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.Evt == "READY" && first {
			first = false
			ready <- nil
			continue
		}
		if m.Cmd == "DISPATCH" {
			r.dispatch(m)
			continue
		}
		r.mu.Lock()
		c := r.wait[m.Nonce]
		delete(r.wait, m.Nonce)
		r.mu.Unlock()
		if c != nil {
			c <- m
		}
	}
}

func (r *rpc) call(cmd, evt string, args any, d time.Duration) (json.RawMessage, error) {
	c := make(chan rpcMsg, 1)
	r.mu.Lock()
	r.n++
	nonce := fmt.Sprint(r.n)
	r.wait[nonce] = c
	r.mu.Unlock()
	v := map[string]any{"cmd": cmd, "nonce": nonce, "args": args}
	if evt != "" {
		v["evt"] = evt
	}
	if err := r.write(1, v); err != nil {
		return nil, err
	}
	select {
	case m := <-c:
		if m.Evt == "ERROR" {
			var e struct {
				Code    int
				Message string
			}
			json.Unmarshal(m.Data, &e)
			return nil, fmt.Errorf("%s (%d)", e.Message, e.Code)
		}
		return m.Data, nil
	case <-r.dead:
		return nil, errors.New("Discord closed")
	case <-time.After(d):
		r.mu.Lock()
		delete(r.wait, nonce)
		r.mu.Unlock()
		return nil, errors.New("no answer from Discord")
	}
}

func (r *rpc) dispatch(m rpcMsg) {
	switch m.Evt {
	case "VOICE_SETTINGS_UPDATE":
		setVoice(m.Data)
	case "SCREENSHARE_STATE_UPDATE":
		var d struct{ Active bool }
		if json.Unmarshal(m.Data, &d) == nil {
			update(func(s *State) { s.Discord.Sharing = d.Active })
		}
	case "VOICE_CHANNEL_SELECT", "VOICE_STATE_CREATE", "VOICE_STATE_UPDATE", "VOICE_STATE_DELETE":
		r.lookAgain()
	case "SPEAKING_START", "SPEAKING_STOP":
		setSpeaking(m.Data, m.Evt == "SPEAKING_START")
	case "NOTIFICATION_CREATE":
		notification(m.Data)
	}
}

func setVoice(b json.RawMessage) {
	var d struct{ Mute, Deaf *bool }
	if json.Unmarshal(b, &d) != nil {
		return
	}
	update(func(s *State) {
		if d.Mute != nil {
			s.Discord.Mute = *d.Mute
		}
		if d.Deaf != nil {
			s.Discord.Deaf = *d.Deaf
		}
	})
}

var (
	curMu      sync.Mutex
	cur        *rpc
	discordNew = make(chan struct{}, 1) // settings changed
)

func discordNote(s string) {
	update(func(x *State) {
		x.Discord = DiscordState{Note: s, Keys: getConfig().UseKeys}
	})
}

func discordRestart() {
	curMu.Lock()
	if cur != nil {
		cur.p.Close()
	}
	curMu.Unlock()
	select {
	case discordNew <- struct{}{}:
	default:
	}
}

var errStop = errors.New("stop")

func discordLoop() {
	wait := func(d time.Duration) {
		select {
		case <-discordNew:
		case <-time.After(d):
		}
	}
	for {
		c := getConfig()
		if c.ClientID == "" || c.Secret == "" {
			discordNote("Set up Discord on the PC")
			wait(time.Hour)
			continue
		}
		p, err := openDiscordPipe()
		if err != nil {
			discordNote("Discord is closed")
			wait(5 * time.Second)
			continue
		}
		err = discordSession(p, c)
		p.Close()
		if err != nil {
			logf("Discord: %v", err)
			discordNote("Discord: " + err.Error())
			// Do not show the permission window again and again.
			if errors.Is(err, errStop) {
				wait(24 * time.Hour)
				continue
			}
		}
		wait(8 * time.Second)
	}
}

func discordSession(p io.ReadWriteCloser, c Config) error {
	r := &rpc{p: p, wait: map[string]chan rpcMsg{}, dead: make(chan struct{}), look: make(chan struct{}, 1)}
	ready := make(chan error, 1)
	go r.loop(ready)
	if err := r.write(0, map[string]any{"v": 1, "client_id": c.ClientID}); err != nil {
		return err
	}
	select {
	case err := <-ready:
		if err != nil {
			return err
		}
	case <-time.After(15 * time.Second):
		return errors.New("no answer from Discord")
	}

	tok := ""
	if c.Refresh != "" {
		t, err := exchange(c, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.Refresh}})
		var bad badGrant
		if errors.As(err, &bad) {
			logf("Discord permission expired: %v", err)
		} else if err != nil {
			return err // no internet, try again later
		}
		tok = t
	}
	if tok == "" {
		discordNote("Click Authorize in Discord on the PC")
		// Discord can refuse screen share or notifications. Then ask again without them.
		type extra struct{ share, notes bool }
		share, notes, tried := !c.NoShare, c.Calls && !c.NoNotes, map[extra]bool{}
		var d json.RawMessage
		var err error
		for _, x := range []extra{{share, notes}, {share, false}, {false, notes}, {false, false}} {
			if tried[x] {
				continue
			}
			tried[x] = true
			scopes := []string{"rpc", "rpc.voice.read", "rpc.voice.write"}
			if x.share {
				scopes = append(scopes, "rpc.screenshare.read", "rpc.screenshare.write")
			}
			if x.notes {
				scopes = append(scopes, "rpc.notifications.read")
			}
			d, err = r.call("AUTHORIZE", "", map[string]any{"client_id": c.ClientID, "scopes": scopes}, 3*time.Minute)
			if err == nil {
				editConfig(func(c *Config) { c.NoShare, c.NoNotes = !x.share, c.Calls && !x.notes })
				break
			}
			if !strings.Contains(strings.ToLower(err.Error()), "scope") {
				break
			}
			logf("Discord refused access (share %v, notifications %v): %v", x.share, x.notes, err)
		}
		if err != nil {
			return fmt.Errorf("%w: %v", errStop, err)
		}
		var a struct{ Code string }
		json.Unmarshal(d, &a)
		tok, err = exchange(c, url.Values{"grant_type": {"authorization_code"}, "code": {a.Code}, "redirect_uri": {redirectURI}})
		if err != nil {
			return fmt.Errorf("%w: %v", errStop, err)
		}
	}
	who, err := r.call("AUTHENTICATE", "", map[string]any{"access_token": tok}, 15*time.Second)
	if err != nil {
		return err
	}
	var auth struct{ User discordUser }
	json.Unmarshal(who, &auth)
	r.me = auth.User.ID
	if _, err := r.call("SUBSCRIBE", "VOICE_SETTINGS_UPDATE", struct{}{}, 15*time.Second); err != nil {
		return err
	}
	d, err := r.call("GET_VOICE_SETTINGS", "", struct{}{}, 15*time.Second)
	if err != nil {
		return err
	}
	share := false
	if !getConfig().NoShare {
		_, e := r.call("SUBSCRIBE", "SCREENSHARE_STATE_UPDATE", struct{}{}, 15*time.Second)
		if share = e == nil; !share {
			logf("Discord screen share is not available: %v", e)
		}
	}
	curMu.Lock()
	cur = r
	curMu.Unlock()
	update(func(s *State) { s.Discord = DiscordState{Ready: true, CanShare: share} })
	setVoice(d)
	logf("Discord connected, screen share: %v", share)
	if _, err := r.call("SUBSCRIBE", "VOICE_CHANNEL_SELECT", struct{}{}, 15*time.Second); err != nil {
		logf("Discord room is not available: %v", err)
	}
	r.lookAgain()
	go voiceLoop(r)
	if c = getConfig(); c.Calls {
		if !c.NoNotes {
			if _, err := r.call("SUBSCRIBE", "NOTIFICATION_CREATE", struct{}{}, 15*time.Second); err != nil {
				logf("Discord notifications are not available: %v", err)
			}
		}
		go watchCalls(r)
	}
	<-r.dead
	curMu.Lock()
	cur = nil
	curMu.Unlock()
	discordNote("Discord is closed")
	return nil
}

type badGrant struct{ s string }

func (b badGrant) Error() string { return b.s }

func exchange(c Config, v url.Values) (string, error) {
	v.Set("client_id", c.ClientID)
	v.Set("client_secret", c.Secret)
	h := &http.Client{Timeout: 20 * time.Second}
	res, err := h.PostForm(tokenURL, v)
	if err != nil {
		return "", errors.New("could not reach discord.com")
	}
	defer res.Body.Close()
	var t struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t)
	if t.Access == "" {
		s := strings.TrimSpace(t.Error + " " + t.Desc)
		if t.Error == "invalid_client" {
			s = "the Client Secret is wrong"
		}
		if res.StatusCode >= 500 || res.StatusCode == 429 || s == "" {
			return "", fmt.Errorf("discord.com answered %d", res.StatusCode)
		}
		return "", badGrant{s}
	}
	editConfig(func(x *Config) { x.Refresh = t.Refresh })
	return t.Access, nil
}

func discordCommand(a string) {
	curMu.Lock()
	r := cur
	curMu.Unlock()
	s := getState().Discord
	if r == nil {
		if getConfig().UseKeys && (a == "mute" || a == "deaf") {
			discordKeys(a)
		}
		return
	}
	var err error
	var d json.RawMessage
	switch a {
	case "mute":
		if s.Mute || s.Deaf {
			d, err = r.call("SET_VOICE_SETTINGS", "", map[string]any{"mute": false, "deaf": false}, 8*time.Second)
		} else {
			d, err = r.call("SET_VOICE_SETTINGS", "", map[string]any{"mute": true}, 8*time.Second)
		}
		setVoice(d)
	case "deaf":
		d, err = r.call("SET_VOICE_SETTINGS", "", map[string]any{"deaf": !s.Deaf}, 8*time.Second)
		setVoice(d)
	case "leave":
		_, err = r.call("SELECT_VOICE_CHANNEL", "", map[string]any{"channel_id": nil, "force": true}, 8*time.Second)
	case "answer", "decline":
		callCommand(r, a)
	case "share":
		if s.CanShare {
			// Without a program chosen, Discord opens its own share window.
			_, err = r.call("TOGGLE_SCREENSHARE", "", struct{}{}, 8*time.Second)
			if err == nil && !s.Sharing {
				discordPickScreen()
			}
		}
	}
	if err != nil {
		logf("Discord %s: %v", a, err)
	}
}
