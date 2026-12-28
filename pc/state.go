package main

import (
	"fmt"
	"os"
	"reflect"
	"sync"
	"time"
)

type Battery struct {
	Known    bool   `json:"known"`
	On       bool   `json:"on"`
	Pct      int    `json:"pct"`
	Charging bool   `json:"charging"`
	Note     string `json:"note"`
}

type DiscordState struct {
	Ready    bool      `json:"ready"` // true when we see the real state
	Keys     bool      `json:"keys"`  // hotkey mode, state unknown
	Mute     bool      `json:"mute"`
	Deaf     bool      `json:"deaf"`
	Sharing  bool      `json:"sharing"`
	CanShare bool      `json:"canShare"`
	Note     string    `json:"note"`
	Room     *Room     `json:"room"` // nil when not in voice
	Call     *Call     `json:"call"` // nil when nobody calls
	hush     time.Time // a call was just answered: do not show it again before then
}

type SpotifyState struct {
	Open    bool   `json:"open"`
	Playing bool   `json:"playing"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Vol     *int   `json:"vol,omitempty"` // 0-100, nil when not known
}

type State struct {
	T       string       `json:"t"`
	PC      string       `json:"pc"`
	Discord DiscordState `json:"discord"`
	Spotify SpotifyState `json:"spotify"`
	Headset Battery      `json:"headset"`
	Mouse   Battery      `json:"mouse"`
	Clip    ClipState    `json:"clip"`
}

var (
	stMu sync.Mutex
	st   = State{T: "state"}
	subs = map[chan struct{}]bool{}
)

func getState() State { stMu.Lock(); defer stMu.Unlock(); return st }

// update changes the state and wakes every connected tablet if something changed.
func update(f func(*State)) {
	stMu.Lock()
	defer stMu.Unlock()
	old := st
	f(&st)
	if reflect.DeepEqual(old, st) {
		return
	}
	for c := range subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func subscribe() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	stMu.Lock()
	subs[c] = true
	stMu.Unlock()
	return c, func() { stMu.Lock(); delete(subs, c); stMu.Unlock() }
}

var (
	logMu    sync.Mutex
	logLines []string
)

func logf(f string, a ...any) {
	s := time.Now().Format("15:04:05 ") + fmt.Sprintf(f, a...)
	logMu.Lock()
	logLines = append(logLines, s)
	if len(logLines) > 60 {
		logLines = logLines[len(logLines)-60:]
	}
	logMu.Unlock()
	if os.Getenv("PCPANEL_DEBUG") != "" {
		fmt.Fprintln(os.Stderr, s)
	}
}

func getLog() []string { logMu.Lock(); defer logMu.Unlock(); return append([]string{}, logLines...) }
