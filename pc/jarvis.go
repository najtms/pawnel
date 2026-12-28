package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Voice commands: "Jarvis, clip this". The speech engine works on this PC, without the internet.
// Sound and other talk are never kept, shown or logged.

const wakeWord = "jarvis"

type spoken struct {
	do      string
	careful bool                    // it opens the microphone or shows the screen
	when    func(DiscordState) bool // nil: always
}

// "Mute me" must never unmute, so each command checks the state first.
var spokenCommands = map[string]spoken{
	"clip this":    {"clip", false, nil},
	"clip that":    {"clip", false, nil},
	"mute me":      {"mute", false, func(d DiscordState) bool { return !d.Mute && !d.Deaf }},
	"unmute me":    {"mute", true, func(d DiscordState) bool { return d.Mute || d.Deaf }},
	"deafen me":    {"deaf", false, func(d DiscordState) bool { return !d.Deaf }},
	"undeafen me":  {"deaf", true, func(d DiscordState) bool { return d.Deaf }},
	"share screen": {"share", true, func(d DiscordState) bool { return !d.Sharing }},
	"stop sharing": {"share", false, func(d DiscordState) bool { return d.Sharing }},
}

// The engine's dictionary has no "unmute" and "undeafen", and it hears them as these.
var alsoSaid = map[string]string{"on mute me": "unmute me", "on deafen me": "undeafen me", "stop sharing screen": "stop sharing"}

// Other words the engine may choose, so that ordinary talk does not become a command.
const otherWords = "travis marvin service harvest the you please i will can just what is did come open later should him it are a to for was so that this me your my screen share clip stop mute time"

func grammar() string {
	l := append(strings.Fields(otherWords), "[unk]")
	for c := range spokenCommands {
		if !strings.HasPrefix(c, "un") {
			l = append(l, wakeWord+" "+c)
		}
	}
	for c := range alsoSaid {
		l = append(l, wakeWord+" "+c)
	}
	slices.Sort(l)
	b, _ := json.Marshal(l)
	return string(b)
}

// spokenCommand finds the command after the last "jarvis". It must be all that follows.
func spokenCommand(text string) (c string, called bool) {
	i := strings.LastIndex(" "+text+" ", " "+wakeWord+" ")
	if i < 0 {
		return "", false
	}
	c = strings.TrimSpace(text[i+len(wakeWord):])
	if a := alsoSaid[c]; a != "" {
		c = a
	}
	if _, ok := spokenCommands[c]; !ok {
		return "", true
	}
	return c, true
}

type Listening struct {
	On    bool   `json:"on"`
	Mic   string `json:"mic"`
	Note  string `json:"note"`
	Heard string `json:"heard"` // the last time it was called, not other talk
}

var (
	listening   Listening
	listeningMu sync.Mutex
)

func setListening(f func(*Listening)) {
	listeningMu.Lock()
	f(&listening)
	listeningMu.Unlock()
}

func getListening() Listening {
	listeningMu.Lock()
	defer listeningMu.Unlock()
	return listening
}

// heard returns what to do, or why nothing is done.
func heard(text string, sure float32, s State) (do, why string) {
	c, ok := spokenCommands[text]
	switch {
	case !ok:
		return "", "unknown"
	case sure < .4 || c.careful && sure < .6:
		return "", "not sure enough"
	case c.do == "clip" && !s.Clip.On:
		return "", "Instant Replay is off"
	case c.when != nil && !s.Discord.Ready:
		return "", "Discord is not connected"
	case c.when != nil && !c.when(s.Discord):
		return "", "already so"
	}
	return c.do, ""
}

func jarvisLoop() {
	on := func() bool { return getConfig().Voice }
	for {
		if !on() {
			setListening(func(l *Listening) { *l = Listening{} })
			time.Sleep(time.Second)
			continue
		}
		err := listen(on, func(text string, sure float32) {
			c, called := spokenCommand(text)
			if !called {
				return
			}
			note := "Jarvis, but no command"
			if c != "" {
				do, why := heard(c, sure, getState())
				if note = c + ": " + why; do != "" {
					note = c + ": sent"
					go command(do)
				}
				note += fmt.Sprintf(" (%.2f)", sure)
			}
			setListening(func(l *Listening) { l.Heard = time.Now().Format("15:04:05 ") + note })
		})
		if err != nil {
			logf("voice commands: %v", err)
			setListening(func(l *Listening) { *l = Listening{Note: err.Error()} })
			for i := 0; i < 10 && on(); i++ {
				time.Sleep(time.Second)
			}
		}
	}
}
