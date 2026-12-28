package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	tcpPort  = 47620 // tablet connection (TLS) and UDP search
	webPort  = 47621 // setup page, this PC only
	wakePort = 47622 // UDP on the tablet
)

type msg struct {
	T     string `json:"t"`
	Code  string `json:"code,omitempty"`
	Token string `json:"token,omitempty"`
	Name  string `json:"name,omitempty"`
	A     string `json:"a,omitempty"`
	PC    string `json:"pc,omitempty"`
	Msg   string `json:"msg,omitempty"`
	Why   string `json:"why,omitempty"`
}

// ---- pairing code -------------------------------------------------------

var pair struct {
	sync.Mutex
	code  string
	tries int
	until time.Time
}

func newCode() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1e8))
	return fmt.Sprintf("%08d", n.Int64())
}

func pairCode() string {
	pair.Lock()
	defer pair.Unlock()
	if pair.code == "" {
		pair.code = newCode()
	}
	return pair.code
}

// checkCode allows 5 wrong codes, then makes a new code and waits a minute.
func checkCode(c string) string {
	pair.Lock()
	defer pair.Unlock()
	if time.Now().Before(pair.until) {
		return "locked"
	}
	if pair.code != "" && subtle.ConstantTimeCompare([]byte(c), []byte(pair.code)) == 1 {
		pair.code, pair.tries = newCode(), 0
		return ""
	}
	if pair.tries++; pair.tries >= 5 {
		pair.code, pair.tries, pair.until = newCode(), 0, time.Now().Add(time.Minute)
		return "locked"
	}
	return "code"
}

// ---- certificate --------------------------------------------------------

func certificate() (tls.Certificate, error) {
	c := getConfig()
	if c.CertPEM != "" {
		if t, err := tls.X509KeyPair([]byte(c.CertPEM), []byte(c.KeyPEM)); err == nil {
			return t, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	sn, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{
		SerialNumber: sn, Subject: pkix.Name{CommonName: "PC Panel"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().AddDate(30, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	cp := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	kp := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})
	editConfig(func(c *Config) { c.CertPEM, c.KeyPEM = string(cp), string(kp) })
	return tls.X509KeyPair(cp, kp)
}

// ---- tablet connections -------------------------------------------------

type client struct {
	conn  net.Conn
	mu    sync.Mutex
	name  string
	token string
}

func (c *client) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = c.conn.Write(append(b, '\n'))
	return err
}

var (
	clMu    sync.Mutex
	clients = map[*client]bool{}
)

func connected() []string {
	clMu.Lock()
	defer clMu.Unlock()
	var n []string
	for c := range clients {
		n = append(n, c.name)
	}
	return n
}

func sayBye(why string) {
	clMu.Lock()
	cs := make([]*client, 0)
	for c := range clients {
		cs = append(cs, c)
	}
	clMu.Unlock()
	var wg sync.WaitGroup
	for _, c := range cs {
		wg.Add(1)
		go func() { defer wg.Done(); c.send(msg{T: "bye", Why: why}) }()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

func dropTablets() {
	clMu.Lock()
	defer clMu.Unlock()
	for c := range clients {
		c.conn.Close()
	}
}

func serve() error {
	crt, err := certificate()
	if err != nil {
		return err
	}
	raw, err := net.Listen("tcp4", fmt.Sprintf(":%d", tcpPort))
	if err != nil {
		return err
	}
	l := tls.NewListener(raw, &tls.Config{Certificates: []tls.Certificate{crt}, MinVersion: tls.VersionTLS12})
	go discovery()
	go waker()
	go func() {
		slots := make(chan struct{}, 16)
		for {
			c, err := l.Accept()
			if err != nil {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); handle(c) }()
			default:
				c.Close()
			}
		}
	}()
	return nil
}

func handle(conn net.Conn) {
	defer conn.Close()
	c := &client{conn: conn}
	r := bufio.NewReaderSize(conn, 4096)
	read := func(d time.Duration) (m msg, err error) {
		conn.SetReadDeadline(time.Now().Add(d))
		line, err := r.ReadSlice('\n') // fails when a line is over 4096 bytes
		if err != nil {
			return m, err
		}
		return m, json.Unmarshal(line, &m)
	}
	m, err := read(10 * time.Second)
	if err != nil {
		return
	}
	ip, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	host := pcName()
	switch m.T {
	case "pair":
		if e := checkCode(m.Code); e != "" {
			logf("pairing refused (%s) from %s", e, ip)
			c.send(msg{T: "err", Msg: e})
			return
		}
		name := m.Name
		if r := []rune(name); len(r) > 60 {
			name = string(r[:60])
		}
		c.token, c.name = randHex(32), name
		// one tablet: a new pairing replaces the old one
		if editConfig(func(x *Config) { x.Tablets = []Tablet{{Name: name, Token: c.token, IP: ip}} }) != nil {
			c.send(msg{T: "err", Msg: "save"})
			return
		}
		dropTablets()
		logf("paired with %s", name)
		c.send(msg{T: "paired", Token: c.token, PC: host})
	case "hello":
		for _, t := range getConfig().Tablets {
			if len(m.Token) == len(t.Token) && subtle.ConstantTimeCompare([]byte(m.Token), []byte(t.Token)) == 1 {
				c.token, c.name = t.Token, t.Name
				if t.IP != ip {
					editConfig(func(x *Config) {
						for i := range x.Tablets {
							if x.Tablets[i].Token == c.token {
								x.Tablets[i].IP = ip
							}
						}
					})
				}
			}
		}
		if c.token == "" {
			c.send(msg{T: "err", Msg: "token"})
			return
		}
	default:
		return
	}

	clMu.Lock()
	clients[c] = true
	clMu.Unlock()
	logf("%s connected", c.name)
	ch, stop := subscribe()
	quit := make(chan struct{})
	defer func() {
		close(quit)
		stop()
		clMu.Lock()
		delete(clients, c)
		clMu.Unlock()
		logf("%s disconnected", c.name)
	}()
	c.send(getState())
	go func() {
		for {
			select {
			case <-ch:
				if c.send(getState()) != nil {
					conn.Close()
					return
				}
			case <-quit:
				return
			}
		}
	}()
	for {
		m, err := read(35 * time.Second)
		if err != nil {
			return
		}
		switch m.T {
		case "ping":
			c.send(msg{T: "pong"})
		case "cmd":
			if v, ok := strings.CutPrefix(m.A, "vol:"); ok {
				// not in a goroutine: the steps of a drag must stay in order
				if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
					spotifyVolume(n)
				}
				continue
			}
			go command(m.A)
		}
	}
}

// The only programs a tablet can open, by the link type each one registers in Windows.
var apps = map[string]string{
	"app:discord": "discord://", "app:steam": "steam://open/main", "app:spotify": "spotify:",
	"app:claude": "claude://", "app:vscode": "vscode://",
}

func command(a string) {
	if u := apps[a]; u != "" {
		openBrowser(u)
		return
	}
	switch a {
	case "mute", "deaf", "share", "leave", "answer", "decline":
		discordCommand(a)
	case "prev", "next", "play":
		spotifyCommand(a)
	case "clip", "replay:on", "replay:off":
		clipCommand(a)
	}
}

func pcName() string {
	h, err := os.Hostname()
	if err != nil {
		return "PC"
	}
	return h
}

// ---- finding each other -------------------------------------------------

const searchWord = "PCPANEL?"

func discovery() {
	for {
		p, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", tcpPort))
		if err != nil {
			logf("search is off: %v", err)
			time.Sleep(30 * time.Second)
			continue
		}
		buf := make([]byte, 256)
		for {
			n, from, err := p.ReadFrom(buf)
			if err != nil {
				if _, ok := err.(net.Error); ok {
					time.Sleep(50 * time.Millisecond)
				}
				if strings.Contains(err.Error(), "closed") {
					break
				}
				continue
			}
			if string(buf[:n]) == searchWord {
				b, _ := json.Marshal(map[string]any{"t": "here", "pc": pcName()})
				p.WriteTo(b, from)
			}
		}
	}
}

var wakeNow = make(chan struct{}, 1)

func wakeSoon() {
	select {
	case wakeNow <- struct{}{}:
	default:
	}
}

// wakePacket has the time now and the time of the last PC start or resume.
func wakePacket(token string, now, start int64) string {
	ts := fmt.Sprintf("%d.%d", now, start)
	h := hmac.New(sha256.New, []byte(token))
	h.Write([]byte("wake" + ts))
	return "PCPANEL-WAKE " + ts + " " + hex.EncodeToString(h.Sum(nil))
}

// waker calls the tablet while it is not connected: every 4 s for the first
// 3 minutes after a start or resume, later every 30 s.
func waker() {
	start := time.Now()
	for {
		if len(connected()) == 0 {
			for _, t := range getConfig().Tablets {
				p := []byte(wakePacket(t.Token, time.Now().UnixMilli(), start.UnixMilli()))
				if c, err := net.ListenPacket("udp4", ":0"); err == nil {
					if ip := net.ParseIP(t.IP); ip != nil {
						c.WriteTo(p, &net.UDPAddr{IP: ip, Port: wakePort})
					}
					c.WriteTo(p, &net.UDPAddr{IP: net.IPv4bcast, Port: wakePort})
					c.Close()
				}
			}
		}
		d := 30 * time.Second
		if time.Since(start) < 3*time.Minute {
			d = 4 * time.Second
		}
		select {
		case <-wakeNow:
			start = time.Now()
		case <-time.After(d):
		}
	}
}

func localIPs() []string {
	out := []string{}
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			out = append(out, n.IP.String())
		}
	}
	return out
}
