package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// The voice room the user is in, and calls that ring.

type Person struct {
	id       string
	Name     string `json:"name"`
	Pic      string `json:"pic"` // like Call.Pic
	Me       bool   `json:"me"`
	Muted    bool   `json:"muted"`
	Deaf     bool   `json:"deaf"`
	Speaking bool   `json:"speaking"`
}

type Room struct {
	id     string
	Name   string   `json:"name"`
	Server string   `json:"server"`
	Count  int      `json:"count"`
	People []Person `json:"people"` // the first 30
}

type Call struct {
	Name    string    `json:"name"`
	Pic     string    `json:"pic"`     // on Discord's picture server, or empty
	Decline bool      `json:"decline"` // false: the tablet can only hide the call
	Busy    bool      `json:"busy"`
	Note    string    `json:"note"`
	channel string    // empty when only Discord's window told us
	window  bool      // seen in Discord's window
	until   time.Time // when a call that is not seen in the window is taken as over
}

const callLasts = 30 * time.Second

// lookAgain asks voiceLoop to read the room again.
func (r *rpc) lookAgain() {
	select {
	case r.look <- struct{}{}:
	default:
	}
}

// voiceLoop reads the whole room again after every change.
func voiceLoop(r *rpc) {
	on, server := "", ""
	for {
		select {
		case <-r.dead:
			return
		case <-r.look:
		}
		d, err := r.call("GET_SELECTED_VOICE_CHANNEL", "", struct{}{}, 8*time.Second)
		if err != nil {
			logf("Discord room: %v", err)
			update(func(s *State) { s.Discord.Room = nil })
			continue
		}
		var c struct {
			ID, Name string
			Guild    string `json:"guild_id"`
			States   []struct {
				Nick  string
				State struct {
					Mute, Deaf, Suppress bool
					SelfMute             bool `json:"self_mute"`
					SelfDeaf             bool `json:"self_deaf"`
				} `json:"voice_state"`
				User discordUser
			} `json:"voice_states"`
		}
		json.Unmarshal(d, &c) // null when not in a room
		if c.ID != on {
			for _, x := range []struct{ cmd, id string }{{"UNSUBSCRIBE", on}, {"SUBSCRIBE", c.ID}} {
				for _, e := range []string{"VOICE_STATE_CREATE", "VOICE_STATE_UPDATE", "VOICE_STATE_DELETE", "SPEAKING_START", "SPEAKING_STOP"} {
					if x.id != "" {
						if _, err := r.call(x.cmd, e, map[string]any{"channel_id": x.id}, 8*time.Second); err != nil {
							logf("Discord %s: %v", e, err)
						}
					}
				}
			}
			on, server = c.ID, ""
			if c.Guild != "" {
				var g struct{ Name string }
				if d, err := r.call("GET_GUILD", "", map[string]any{"guild_id": c.Guild}, 8*time.Second); err == nil {
					json.Unmarshal(d, &g)
				}
				server = g.Name
			}
			r.lookAgain() // someone may have come before the subscription
		}
		var room *Room
		if c.ID != "" {
			room = &Room{id: c.ID, Name: c.Name, Server: server, Count: len(c.States), People: []Person{}}
			var others []string
			for _, v := range c.States {
				p := Person{id: v.User.ID, Name: v.Nick, Pic: v.User.pic(), Me: v.User.ID == r.me, Muted: v.State.Mute || v.State.SelfMute || v.State.Suppress, Deaf: v.State.Deaf || v.State.SelfDeaf}
				if p.Name == "" {
					p.Name = v.User.name()
				}
				if !p.Me {
					others = append(others, p.Name)
				}
				if len(room.People) < 30 {
					room.People = append(room.People, p)
				}
			}
			if room.Name == "" { // private calls have no name
				if room.Name = strings.Join(others, ", "); room.Name == "" {
					room.Name = "Private call"
				}
			}
		}
		update(func(s *State) {
			if old := s.Discord.Room; old != nil && room != nil && old.id == room.id {
				for i := range room.People {
					for _, p := range old.People {
						if p.id == room.People[i].id {
							room.People[i].Speaking = p.Speaking
						}
					}
				}
			}
			s.Discord.Room = room
			if c := s.Discord.Call; c != nil && room != nil && c.channel == room.id {
				s.Discord.Call = nil // answered on the PC
			}
		})
	}
}

type discordUser struct {
	ID, Username string
	Global       string `json:"global_name"`
	Avatar       string
}

func (u discordUser) pic() string {
	if u.ID == "" || u.Avatar == "" {
		return ""
	}
	return picURL("https://cdn.discordapp.com/avatars/"+url.PathEscape(u.ID)+"/"+url.PathEscape(u.Avatar)+".png", 64)
}

func (u discordUser) name() string {
	if u.Global != "" {
		return u.Global
	}
	return u.Username
}

func setSpeaking(b json.RawMessage, on bool) {
	var d struct {
		User string `json:"user_id"`
	}
	json.Unmarshal(b, &d)
	update(func(s *State) {
		if s.Discord.Room == nil {
			return
		}
		// a copy, because the old state is still compared and sent
		room := *s.Discord.Room
		room.People = append([]Person{}, room.People...)
		for i := range room.People {
			if room.People[i].id == d.User {
				room.People[i].Speaking = on
			}
		}
		s.Discord.Room = &room
	})
}

// notification starts a call. Everything that is not a call is dropped here and never logged or sent.
func notification(b json.RawMessage) {
	var n struct {
		Channel string `json:"channel_id"`
		Icon    string `json:"icon_url"`
		Title   string
		Message struct {
			Type   int
			Author discordUser
			Call   struct {
				Ended string `json:"ended_timestamp"`
			}
		}
	}
	if json.Unmarshal(b, &n) != nil {
		return
	}
	if t := n.Message.Type; t != 0 && t != 19 { // not a message or a reply
		logf("Discord notification of type %d", t)
	}
	if n.Message.Type != 3 || n.Message.Call.Ended != "" || n.Channel == "" {
		return
	}
	c := Call{Name: n.Title, Pic: picURL(n.Icon, 128), channel: n.Channel, until: time.Now().Add(callLasts)}
	if c.Name == "" {
		c.Name = n.Message.Author.name()
	}
	update(func(s *State) { s.Discord.Call = &c })
}

// picURL allows only Discord's own picture servers.
func picURL(s string, size int) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host != "cdn.discordapp.com" && u.Host != "media.discordapp.net" {
		return ""
	}
	u.RawQuery = fmt.Sprintf("size=%d", size)
	return u.String()
}

// watchCalls looks for a ringing call in Discord's window and ends calls that are over.
func watchCalls(r *rpc) {
	runtime.LockOSThread() // never unlocked: the thread ends with this function
	find, stop := callFinder()
	defer stop()
	for {
		start, name, seen := time.Now(), "", false
		if len(connected()) > 0 {
			name, seen = find()
		}
		// Looking takes longer in a big Discord window. Never use more than a twentieth of the time.
		wait := max(2*time.Second, 20*time.Since(start))
		seeCall(name, seen)
		select {
		case <-r.dead:
			return
		case <-time.After(wait):
		}
	}
}

func seeCall(name string, seen bool) {
	update(func(s *State) {
		d, now := &s.Discord, time.Now()
		c := d.Call
		if !d.Ready {
			return
		}
		if seen && now.After(d.hush) {
			n := Call{}
			if c != nil {
				n = *c
			}
			if n.Name == "" {
				n.Name = name
			}
			n.Decline, n.window = true, true
			d.Call = &n
		} else if c != nil && !seen && (c.window || now.After(c.until)) {
			d.Call = nil
		}
	})
}

// callCommand does "answer" or "decline".
func callCommand(r *rpc, a string) {
	var c *Call
	change := func(f func(*Call)) {
		update(func(s *State) {
			if s.Discord.Call != nil {
				n := *s.Discord.Call
				f(&n)
				s.Discord.Call = &n
			}
		})
	}
	change(func(n *Call) {
		if !n.Busy {
			n.Busy, n.Note = true, ""
			x := *n
			c = &x
		}
	})
	if c == nil {
		return
	}
	err := errors.New("not possible without Discord's window")
	if a == "answer" && c.channel != "" {
		// force: also when the user is in another room, as Discord's own button does
		_, err = r.call("SELECT_VOICE_CHANNEL", "", map[string]any{"channel_id": c.channel, "force": true, "timeout": 10}, 12*time.Second)
	}
	if a == "decline" && !c.window {
		err = nil // only hidden on the tablet
	}
	if err != nil && pressCall(a == "answer") {
		err = nil
	}
	if err != nil {
		logf("Discord %s: %v", a, err)
		change(func(n *Call) { n.Busy, n.Note = false, "That did not work. Use Discord on the PC." })
		return
	}
	update(func(s *State) { s.Discord.Call, s.Discord.hush = nil, time.Now().Add(4*time.Second) })
}
