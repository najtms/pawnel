package main

import (
	"bufio"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeHID struct{ ans map[[2]byte][][]byte }

func (f *fakeHID) Close() error { return nil }
func (f *fakeHID) ask(q []byte, _ time.Duration, m func([]byte) bool) ([]byte, error) {
	for _, b := range f.ans[[2]byte{q[0], q[1]}] {
		b = append(b, make([]byte, 62-len(b))...)
		if m(b) {
			return b, nil
		}
	}
	return nil, errors.New("timeout")
}
func opener(pid uint16, a map[[2]byte][][]byte) func(v, p uint16) (hidDev, error) {
	return func(v, p uint16) (hidDev, error) {
		if p == pid {
			return &fakeHID{a}, nil
		}
		return nil, errors.New("not plugged in")
	}
}

func TestBatteries(t *testing.T) {
	m := readMouse(opener(0x0F98, map[[2]byte][][]byte{{0x52, 1}: {{0x44, 1}, {0x53, 1, 1}}, {0x50, 2}: {{0xFF}, {0x51, 2, 0x1D, 0}}}))
	if !m.On || m.Pct != 29 || m.Charging {
		t.Fatal(m)
	}
	if m = readMouse(opener(0x0F98, map[[2]byte][][]byte{{0x52, 1}: {{0x53, 1, 0}}})); m.On || !m.Known {
		t.Fatal(m)
	}
	h := readHeadset(opener(0x05B7, map[[2]byte][][]byte{{0x66, 0x82}: {{0x66, 0x82, 1}}, {0x66, 0x89}: {{0x66, 0x89, 0x0F, 0x10, 71}}, {0x66, 0x8A}: {{0x66, 0x8A, 1}}}))
	if !h.On || h.Pct != 71 || !h.Charging {
		t.Fatal(h)
	}
	if h = readHeadset(opener(1, nil)); h.Known || h.Note != "not plugged in" {
		t.Fatal(h)
	}
	if k := keep(Battery{Known: true, On: true, Pct: 50}, Battery{Note: "no battery answer"}); k.Pct != 50 {
		t.Fatal(k)
	}
}

// android/make.py writes licenses.txt.
func TestLicenses(t *testing.T) {
	a, err := os.ReadFile("../THIRD-PARTY-NOTICES.md")
	b, err2 := os.ReadFile("../LICENSE")
	if err != nil || err2 != nil {
		t.Skip("not in the project folder")
	}
	lf := func(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }
	want := regexp.MustCompile("(?m)^#+ |^```\n|\\*\\*|`").ReplaceAllString(lf(a), "") + "\n" + lf(b)
	if lf(licenses) != want {
		t.Fatal("licenses.txt is not the same as THIRD-PARTY-NOTICES.md and LICENSE")
	}
}

func TestSpotifyTitle(t *testing.T) {
	s := spotifyFrom("Artist - Song - Live", SpotifyState{})
	if !s.Playing || s.Artist != "Artist" || s.Title != "Song - Live" {
		t.Fatal(s)
	}
	if s = spotifyFrom("Spotify Free", s); !s.Open || s.Playing || s.Title != "Song - Live" {
		t.Fatal(s)
	}
	v := 40
	s.Vol = &v
	if s = spotifyFrom("Artist - Next", s); s.Vol != &v {
		t.Fatal("volume lost on a new song")
	}
	if s = spotifyFrom("", s); s.Open || s.Vol != nil {
		t.Fatal(s)
	}
}

type tab struct {
	c net.Conn
	r *bufio.Reader
}

func dial(t *testing.T) *tab {
	c, err := tls.Dial("tcp", "127.0.0.1:47620", &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	return &tab{c, bufio.NewReader(c)}
}
func (x *tab) send(s string) { x.c.Write([]byte(s + "\n")) }
func (x *tab) recv(t *testing.T) map[string]any {
	x.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	l, err := x.r.ReadString('\n')
	if err != nil {
		return nil
	}
	var m map[string]any
	json.Unmarshal([]byte(l), &m)
	return m
}

func frame(op uint32, s string) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b, op)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(s)))
	return append(b, s...)
}

func fakeDiscord(p io.ReadWriteCloser, refuseShare bool) {
	mute, deaf, share, in, reads := false, false, false, "7", 0
	for {
		h := make([]byte, 8)
		if _, err := io.ReadFull(p, h); err != nil {
			return
		}
		b := make([]byte, binary.LittleEndian.Uint32(h[4:]))
		io.ReadFull(p, b)
		if h[0] == 0 {
			p.Write(frame(1, `{"cmd":"DISPATCH","evt":"READY","data":{"v":1}}`))
			continue
		}
		var m struct {
			Cmd, Nonce string
			Args       map[string]any
		}
		json.Unmarshal(b, &m)
		data := "null"
		vs := func() string {
			b, _ := json.Marshal(map[string]bool{"mute": mute, "deaf": deaf})
			return string(b)
		}
		switch m.Cmd {
		case "AUTHORIZE":
			if refuseShare && slices.Contains(m.Args["scopes"].([]any), any("rpc.screenshare.read")) {
				p.Write(frame(1, `{"cmd":"AUTHORIZE","evt":"ERROR","nonce":"`+m.Nonce+`","data":{"code":5000,"message":"OAuth2 Error: invalid_scope"}}`))
				continue
			}
			data = `{"code":"abc"}`
		case "AUTHENTICATE":
			data = `{"user":{"id":"1","username":"me"}}`
		case "GET_SELECTED_VOICE_CHANNEL":
			if reads++; reads == 2 { // now Pawnel knows the room
				p.Write(frame(1, `{"cmd":"DISPATCH","evt":"SPEAKING_START","data":{"user_id":"2"}}`))
			}
			if in == "7" {
				data = `{"id":"7","name":"Gaming","guild_id":"9","voice_states":[{"nick":"Me","voice_state":{"self_mute":true},"user":{"id":"1"}},{"nick":null,"voice_state":{},"user":{"id":"2","username":"amar","global_name":"Amar","avatar":"ab12"}}]}`
			} else if in != "" {
				data = `{"id":"` + in + `","name":"","guild_id":null,"voice_states":[]}`
			}
		case "GET_GUILD":
			data = `{"id":"9","name":"Friends"}`
		case "SELECT_VOICE_CHANNEL":
			in, _ = m.Args["channel_id"].(string)
			p.Write(frame(1, `{"cmd":"DISPATCH","evt":"VOICE_CHANNEL_SELECT","data":{}}`))
		case "SUBSCRIBE":
			var e struct{ Evt string }
			json.Unmarshal(b, &e)
			switch e.Evt {
			case "NOTIFICATION_CREATE":
				p.Write(frame(1, `{"cmd":"DISPATCH","evt":"NOTIFICATION_CREATE","data":{"channel_id":"5","title":"Secret","body":"private","message":{"type":0}}}`))
				p.Write(frame(1, `{"cmd":"DISPATCH","evt":"NOTIFICATION_CREATE","data":{"channel_id":"55","title":"Lejla","icon_url":"https://example.com/a.png","message":{"type":3,"call":{"ended_timestamp":null}}}}`))
			}
		case "GET_VOICE_SETTINGS":
			data = vs()
		case "SET_VOICE_SETTINGS":
			if v, ok := m.Args["mute"].(bool); ok {
				mute = v
			}
			if v, ok := m.Args["deaf"].(bool); ok {
				deaf = v
			}
			data = vs()
			p.Write(frame(1, `{"cmd":"DISPATCH","evt":"VOICE_SETTINGS_UPDATE","data":`+vs()+`}`))
		case "TOGGLE_SCREENSHARE":
			share = !share
			s, _ := json.Marshal(map[string]bool{"active": share})
			p.Write(frame(1, `{"cmd":"DISPATCH","evt":"SCREENSHARE_STATE_UPDATE","data":`+string(s)+`}`))
		}
		p.Write(frame(1, `{"cmd":"`+m.Cmd+`","nonce":"`+m.Nonce+`","data":`+data+`}`))
	}
}

func TestAll(t *testing.T) {
	os.Setenv("PCPANEL_DIR", t.TempDir())
	os.Setenv("PCPANEL_DEBUG", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code") != "abc" || r.Form.Get("client_secret") != "s" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Write([]byte(`{"access_token":"A","refresh_token":"R"}`))
	}))
	tokenURL = srv.URL
	accept := fakePipe(t)
	if err := serve(); err != nil {
		t.Fatal(err)
	}
	url, err := serveSetup()
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := http.Get("http://127.0.0.1:47621/"); r.StatusCode != 403 {
		t.Fatal("setup page open to all")
	}
	if r, _ := http.Get(url()); r.StatusCode != 200 {
		t.Fatal("setup page", r.StatusCode)
	}
	// wrong token, wrong code, right code
	x := dial(t)
	x.send(`{"t":"hello","token":""}`)
	if m := x.recv(t); m["msg"] != "token" {
		t.Fatal(m)
	}
	x = dial(t)
	x.send(`{"t":"pair","code":"x"}`)
	if m := x.recv(t); m["msg"] != "code" {
		t.Fatal(m)
	}
	x = dial(t)
	x.send(`{"t":"pair","name":"Tab","code":"` + pairCode() + `"}`)
	m := x.recv(t)
	tok, _ := m["token"].(string)
	if m["t"] != "paired" || len(tok) != 64 {
		t.Fatal(m)
	}
	x.recv(t)
	x.c.Close()
	// again with the token, config read back from disk
	cfg = Config{}
	loadConfig()
	x = dial(t)
	x.send(`{"t":"hello","token":"` + tok + `"}`)
	if m = x.recv(t); m["t"] != "state" {
		t.Fatal(m)
	}
	x.send(`{"t":"ping"}`)
	if m = x.recv(t); m["t"] != "pong" {
		t.Fatal(m)
	}
	// Spotify volume; not on Windows, where it would change the real one
	if runtime.GOOS != "windows" {
		x.send(`{"t":"cmd","a":"vol:900"}`)
		x.send(`{"t":"cmd","a":"vol:35"}`)
		if m = x.recv(t); m["spotify"].(map[string]any)["vol"] != 35.0 {
			t.Fatal(m)
		}
	}
	// Discord
	editConfig(func(c *Config) { c.ClientID, c.Secret, c.Experimental, c.Calls = "123456789012345678", "s", true, true })
	go func() { fakeDiscord(accept(), false) }()
	go discordLoop()
	until := func(k string, want bool) {
		t.Helper()
		for i := 0; i < 20; i++ {
			m = x.recv(t)
			if m == nil {
				break
			}
			if d, ok := m["discord"].(map[string]any); ok && d[k] == want {
				return
			}
		}
		t.Fatalf("%s never became %v: %v", k, want, m)
	}
	until("ready", true)
	see := func(what string, ok func(d map[string]any) bool) {
		t.Helper()
		for i := 0; i < 40 && m != nil; i++ {
			if d, is := m["discord"].(map[string]any); is && ok(d) {
				return
			}
			m = x.recv(t)
		}
		t.Fatalf("never saw %s: %v", what, m)
	}
	see("the call and the room", func(d map[string]any) bool {
		c, _ := d["call"].(map[string]any)
		r, _ := d["room"].(map[string]any)
		if c == nil || r == nil || c["name"] != "Lejla" || c["pic"] != "" || r["name"] != "Gaming" || r["server"] != "Friends" {
			return false
		}
		l := r["people"].([]any)
		a, b := l[0].(map[string]any), l[1].(map[string]any)
		return a["me"] == true && a["muted"] == true && b["name"] == "Amar" && a["pic"] == "" && b["pic"] == "https://cdn.discordapp.com/avatars/2/ab12.png?size=64" && b["speaking"] == true
	})
	x.send(`{"t":"cmd","a":"answer"}`)
	see("the answered call", func(d map[string]any) bool {
		r, _ := d["room"].(map[string]any)
		return d["call"] == nil && r != nil && r["name"] == "Private call"
	})
	x.send(`{"t":"cmd","a":"leave"}`)
	see("no room", func(d map[string]any) bool { return d["room"] == nil })
	if l := strings.Join(getLog(), " "); strings.Contains(l, "Secret") || strings.Contains(l, "private") {
		t.Fatal("a message is in the log")
	}
	x.send(`{"t":"cmd","a":"mute"}`)
	until("mute", true)
	x.send(`{"t":"cmd","a":"mute"}`)
	until("mute", false)
	x.send(`{"t":"cmd","a":"deaf"}`)
	until("deaf", true)
	x.send(`{"t":"cmd","a":"share"}`)
	until("sharing", true)
	x.send(`{"t":"cmd","a":"share"}`)
	until("sharing", false)
	if getConfig().Refresh != "R" {
		t.Fatal("refresh not saved")
	}
	// search
	u, _ := net.Dial("udp4", "127.0.0.1:47620")
	u.Write([]byte(searchWord))
	u.SetReadDeadline(time.Now().Add(3 * time.Second))
	b := make([]byte, 200)
	n, err := u.Read(b)
	t.Log(string(b[:n]), err)
	if n == 0 {
		t.Fatal("search")
	}
	sayBye("shutdown")
	for {
		m = x.recv(t)
		if m == nil {
			t.Fatal("no bye")
		}
		if m["t"] == "bye" {
			break
		}
	}
	// five wrong codes lock pairing
	last := ""
	for i := 0; i < 6; i++ {
		last = checkCode("no")
	}
	if last != "locked" {
		t.Fatal(last)
	}
	discordRestart()
}

func TestCalls(t *testing.T) {
	get := func() *Call { return getState().Discord.Call }
	update(func(s *State) { s.Discord = DiscordState{Ready: true} })
	defer update(func(s *State) { s.Discord = DiscordState{} })
	seeCall("Amar", true) // only the window knows
	if c := get(); c == nil || c.Name != "Amar" || !c.Decline {
		t.Fatal(c)
	}
	seeCall("", false)
	if get() != nil {
		t.Fatal("the window is gone, the call is not")
	}
	notification(json.RawMessage(`{"channel_id":"5","title":"Lejla","message":{"type":3}}`))
	seeCall("", false)
	if c := get(); c == nil || c.Decline {
		t.Fatal("a call that the window does not show must stay, without Decline", c)
	}
	callCommand(nil, "decline") // hides it, nothing to ask Discord
	seeCall("Lejla", true)
	if get() != nil {
		t.Fatal("came back at once")
	}
	update(func(s *State) { s.Discord.Call = &Call{until: time.Now().Add(-time.Second)} })
	if seeCall("", false); get() != nil {
		t.Fatal("rings forever")
	}
	notification(json.RawMessage(`{"channel_id":"5","message":{"type":3,"call":{"ended_timestamp":"2027-01-01"}}}`))
	if get() != nil {
		t.Fatal("an ended call rings")
	}
	for u, want := range map[string]string{"https://cdn.discordapp.com/avatars/1/a.png?size=1024": "https://cdn.discordapp.com/avatars/1/a.png?size=128",
		"http://cdn.discordapp.com/a": "", "https://cdn.discordapp.com.example.com/a": "", "https://192.168.1.1/a": ""} {
		if g := picURL(u, 128); g != want {
			t.Fatal(u, g)
		}
	}
}

// A pretend NVIDIA App: "stuck" says that a clip is saved but makes no file.
func TestClips(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/old.mp4", nil, 0o600)
	cfgMu.Lock()
	cfg.Experimental = true
	cfgMu.Unlock()
	here, there := net.Pipe()
	on, stuck, locked := true, false, false
	asked, wait1 := 0, 0
	go func() {
		in := bufio.NewScanner(there)
		for in.Scan() {
			var m struct {
				ID     int
				Params struct {
					Name      string
					Arguments struct {
						Action string
						Enable bool
					}
				}
			}
			json.Unmarshal(in.Bytes(), &m)
			if m.ID == 0 {
				continue
			}
			if m.Params.Name != "" {
				asked++
			}
			if m.Params.Name != "" && wait1 > 0 {
				b, _ := json.Marshal(map[string]any{"id": m.ID, "error": map[string]any{"message": "Rate limited", "data": map[string]int{"retryAfter": wait1}}})
				if wait1 == 1 {
					wait1 = 0
				}
				there.Write(append(b, '\n'))
				continue
			}
			switch m.Params.Arguments.Action {
			case "save_instant_replay":
				if !stuck {
					os.MkdirAll(dir+"/Game", 0o700)
					os.WriteFile(dir+"/Game/new.mp4", nil, 0o600)
				}
			case "toggle_instant_replay":
				on = m.Params.Arguments.Enable && !locked
			}
			there.Write([]byte("not json\n"))
			b, _ := json.Marshal(map[string]any{"id": m.ID, "result": map[string]any{"structuredContent": map[string]bool{"instantReplayEnabled": on}}})
			there.Write(append(b, '\n'))
		}
	}()
	end := make(chan error, 1)
	go func() {
		end <- clipSession(here, func() string { return dir }, func() (bool, bool) { return on, true })
	}()
	wait := func(what string, ok func(ClipState) bool) {
		t.Helper()
		for i := 0; i < 700; i++ {
			if ok(getState().Clip) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("never %s: %+v", what, getState().Clip)
	}
	wait("on", func(c ClipState) bool { return c.Has && c.Known && c.On })
	time.Sleep(2500 * time.Millisecond)
	if asked != 0 {
		t.Fatal("asked NVIDIA without a tap")
	}
	wait1 = 1 // refused once, then it works
	clipCommand("clip")
	wait("saved", func(c ClipState) bool { return c.Done && !c.Busy && c.Note == "" })
	clipCommand("replay:off")
	wait("off", func(c ClipState) bool { return !c.On && !c.Busy && !c.Done })
	wait1 = 27 // refused for long: say so and stay connected
	clipCommand("replay:on")
	wait("too many", func(c ClipState) bool { return !c.Busy && c.Known && strings.Contains(c.Note, "try again in 27s") })
	wait1 = 0
	locked = true
	clipCommand("replay:on")
	wait("refused", func(c ClipState) bool { return !c.On && !c.Busy && strings.Contains(c.Note, "did not turn") })
	stuck = true
	clipCommand("clip")
	wait("busy", func(c ClipState) bool { return c.Busy })
	wait("no file", func(c ClipState) bool { return !c.Busy && !c.Done && strings.Contains(c.Note, "No new clip") })
	cfgMu.Lock()
	cfg.Experimental = false
	cfgMu.Unlock()
	if err := <-end; err == nil {
		t.Fatal("goes on without experimental mode")
	}
	there.Close()
}

func TestHeard(t *testing.T) {
	in := func(f func(*State)) State {
		s := State{}
		s.Discord.Ready, s.Clip.On = true, true
		f(&s)
		return s
	}
	free, muted, deaf := in(func(s *State) {}), in(func(s *State) { s.Discord.Mute = true }), in(func(s *State) { s.Discord.Deaf = true })
	for _, c := range []struct {
		text string
		sure float32
		s    State
		do   string
	}{
		{"clip this", .5, free, "clip"}, {"clip this", .3, free, ""}, {"clip this", .9, in(func(s *State) { s.Clip.On = false }), ""},
		{"mute me", .5, free, "mute"}, {"mute me", .9, muted, ""}, {"mute me", .9, deaf, ""},
		{"unmute me", .99, muted, "mute"}, {"unmute me", .5, muted, ""}, {"unmute me", 1, free, ""},
		{"deafen me", .5, muted, "deaf"}, {"deafen me", .9, deaf, ""}, {"undeafen me", 1, deaf, "deaf"}, {"undeafen me", 1, free, ""},
		{"share screen", 1, free, "share"}, {"share screen", .5, free, ""}, {"share screen", 1, in(func(s *State) { s.Discord.Sharing = true }), ""},
		{"stop sharing", .9, free, ""}, {"mute me", .9, in(func(s *State) { s.Discord.Ready = false }), ""}, {"explode", .9, free, ""},
	} {
		if do, _ := heard(c.text, c.sure, c.s); do != c.do {
			t.Errorf("%s %v: %q, want %q", c.text, c.sure, do, c.do)
		}
	}
}

func TestSpokenCommand(t *testing.T) {
	for text, want := range map[string]string{
		"jarvis clip this": "clip this", "jarvis jarvis deafen me": "deafen me", "jarvis on mute me": "unmute me", "jarvis on deafen me": "undeafen me",
		"so jarvis stop sharing screen": "stop sharing", "clip this": "", "jarvis": "", "jarvis [unk] clip this": "", "jarvis clip this later": "", "travis clip this": "", "": "",
	} {
		if c, _ := spokenCommand(text); c != want {
			t.Errorf("%q: %q, want %q", text, c, want)
		}
	}
	if g := grammar(); !strings.Contains(g, `"jarvis on mute me"`) || strings.Contains(g, "unmute") || !strings.Contains(g, `"[unk]"`) {
		t.Error(g)
	}
}

func TestExperimental(t *testing.T) {
	cfgMu.Lock()
	old := cfg
	cfgMu.Unlock()
	defer func() {
		cfgMu.Lock()
		cfg = old
		cfgMu.Unlock()
	}()
	for file, want := range map[string][3]bool{
		`{}`: {}, `{"voice":true}`: {true, false, true}, `{"discordCalls":true}`: {true, true, false}, // from before there was a switch
		`{"experimental":false,"voice":true,"discordCalls":true}`: {}, `{"experimental":true,"voice":true}`: {true, false, true},
	} {
		c, err := readConfig([]byte(file))
		cfgMu.Lock()
		cfg = c
		cfgMu.Unlock()
		if c = getConfig(); err != nil || [3]bool{c.Experimental, c.Calls, c.Voice} != want {
			t.Errorf("%s: %+v %v", file, c, err)
		}
	}
}
