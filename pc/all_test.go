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
	mute, deaf, share := false, false, false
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
			if refuseShare && len(m.Args["scopes"].([]any)) == 5 {
				p.Write(frame(1, `{"cmd":"AUTHORIZE","evt":"ERROR","nonce":"`+m.Nonce+`","data":{"code":5000,"message":"OAuth2 Error: invalid_scope"}}`))
				continue
			}
			data = `{"code":"abc"}`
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
	editConfig(func(c *Config) { c.ClientID, c.Secret = "123456789012345678", "s" })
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
