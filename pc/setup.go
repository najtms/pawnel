package main

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
)

//go:embed setup.html
var setupHTML []byte

//go:embed licenses.txt
var licenses []byte // THIRD-PARTY-NOTICES.md and LICENSE, see TestLicenses

var idRe = regexp.MustCompile(`^\d{15,25}$`)

// The setup page answers only on this PC, and only with the key from the tray
// icon's link, so other websites and programs cannot use it by accident.
func serveSetup() (func() string, error) {
	key := randHex(16)
	host := fmt.Sprintf("127.0.0.1:%d", webPort)
	l, err := net.Listen("tcp4", host)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(setupHTML)
	})
	mux.HandleFunc("GET /licenses", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(licenses)
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		c := getConfig()
		name := ""
		if len(c.Tablets) > 0 {
			name = c.Tablets[0].Name
		}
		json.NewEncoder(w).Encode(map[string]any{
			"state": getState(), "code": pairCode(), "ips": localIPs(), "tablet": name, "online": len(connected()) > 0,
			"discordId": c.ClientID, "hasSecret": c.Secret != "", "useKeys": c.UseKeys, "experimental": c.Experimental, "calls": c.Calls, "voice": c.Voice, "listening": getListening(), "autostart": autostart(), "log": getLog(),
		})
	})
	mux.HandleFunc("POST /api/set", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Do, ID, Secret string
			On             bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		var err error
		switch q.Do {
		case "discord":
			id, sec := strings.TrimSpace(q.ID), strings.TrimSpace(q.Secret)
			old := getConfig()
			if !idRe.MatchString(id) {
				err = fmt.Errorf("The Client ID is a long number. Please check it.")
			} else if sec == "" && (old.Secret == "" || old.ClientID != id) {
				err = fmt.Errorf("Please enter the Client Secret too.")
			} else {
				err = editConfig(func(c *Config) {
					c.ClientID = id
					if sec != "" {
						c.Secret = sec
					}
					c.Refresh, c.NoShare = "", false
				})
				discordRestart()
			}
		case "keys":
			err = editConfig(func(c *Config) { c.UseKeys = q.On })
			update(func(s *State) { s.Discord.Keys = q.On && !s.Discord.Ready })
		case "calls":
			// Turning it on needs a new permission from Discord.
			err = editConfig(func(c *Config) {
				if c.Calls = q.On; q.On {
					c.Refresh, c.NoNotes = "", false
				}
			})
			discordRestart()
		case "experimental":
			had := getConfig().Calls
			err = editConfig(func(c *Config) { c.Experimental = q.On })
			if getConfig().Calls != had {
				discordRestart()
			}
		case "voice":
			err = editConfig(func(c *Config) { c.Voice = q.On })
		case "autostart":
			err = setAutostart(q.On)
		case "forget":
			err = editConfig(func(c *Config) { c.Tablets = nil })
			dropTablets()
		case "battery":
			select {
			case batteryNow <- struct{}{}:
			default:
			}
		default:
			err = fmt.Errorf("unknown action")
		}
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Write([]byte("{}"))
	})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		k := r.Header.Get("X-Key")
		if r.URL.Path == "/" {
			k = r.URL.Query().Get("k")
		}
		if r.Host != host || subtle.ConstantTimeCompare([]byte(k), []byte(key)) != 1 {
			http.Error(w, "Please open this page from the Pawnel icon next to the clock.", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
	go http.Serve(l, h)
	return func() string { return "http://" + host + "/?k=" + key }, nil
}
