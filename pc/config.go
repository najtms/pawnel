package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type Tablet struct {
	Name  string `json:"name"`
	Token string `json:"token"`
	IP    string `json:"ip"`
}

type Config struct {
	CertPEM      string   `json:"cert"`
	KeyPEM       string   `json:"key"`
	Tablets      []Tablet `json:"tablets"`
	ClientID     string   `json:"discordId"`
	Secret       string   `json:"discordSecret"`
	Refresh      string   `json:"discordRefresh"`
	NoShare      bool     `json:"discordNoShare"`
	UseKeys      bool     `json:"useKeys"`
	Experimental bool     `json:"experimental"`   // calls, voice commands and clips
	Calls        bool     `json:"discordCalls"`   // show calls on the tablet
	Voice        bool     `json:"voice"`          // listen for "Jarvis"
	NoNotes      bool     `json:"discordNoNotes"` // Discord refused access to notifications
}

var (
	cfg   Config
	cfgMu sync.Mutex
)

func cfgPath() string {
	if p := os.Getenv("PCPANEL_DIR"); p != "" {
		return filepath.Join(p, "config.dat")
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "PCPanel", "config.dat")
}

// The file holds the pairing token and the Discord secret, so on Windows it is
// encrypted for the current Windows user (see protect in the platform file).
func loadConfig() {
	b, err := os.ReadFile(cfgPath())
	if err != nil {
		return
	}
	if b, err = unprotect(b); err != nil {
		logf("config could not be decrypted, starting fresh: %v", err)
		return
	}
	if cfg, err = readConfig(b); err != nil {
		logf("config is damaged, starting fresh: %v", err)
	}
}

func readConfig(b []byte) (c Config, err error) {
	err = json.Unmarshal(b, &c)
	if !bytes.Contains(b, []byte(`"experimental":`)) { // saved before 2.0
		c.Experimental = c.Calls || c.Voice
	}
	return c, err
}

// editConfig changes the config and saves it.
func editConfig(f func(*Config)) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	f(&cfg)
	b, _ := json.Marshal(&cfg)
	b, err := protect(b)
	if err != nil {
		logf("config not saved: %v", err)
		return err
	}
	p := cfgPath()
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err = os.WriteFile(p+".tmp", b, 0o600); err == nil {
		err = os.Rename(p+".tmp", p)
	}
	if err != nil {
		logf("config not saved: %v", err)
	}
	return err
}

// getConfig leaves out what experimental mode does not allow now. The choices stay saved.
func getConfig() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := cfg
	c.Tablets = append([]Tablet(nil), cfg.Tablets...)
	c.Calls, c.Voice = c.Calls && c.Experimental, c.Voice && c.Experimental
	return c
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
