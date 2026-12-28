package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Clips with NVIDIA's Instant Replay, through the MCP server that comes with the NVIDIA App.
// It is a small program that reads one JSON message per line and answers the same way.

type ClipState struct {
	Has   bool   `json:"has"`   // the NVIDIA App on this PC can do this
	Known bool   `json:"known"` // On is what NVIDIA says now
	On    bool   `json:"on"`
	Busy  bool   `json:"busy"`
	Done  bool   `json:"done"` // a clip was just saved
	Note  string `json:"note"` // what went wrong
}

const (
	clipLook  = time.Second     // between two looks at the state
	clipShown = 5 * time.Second // how long Done and Note stay
)

var clipDo = make(chan string, 1)

// clipCommand takes "clip", "replay:on" and "replay:off". While one runs, others are dropped.
func clipCommand(a string) {
	if getState().Clip.Busy {
		return
	}
	select {
	case clipDo <- a:
	default:
	}
}

func clipLoop() {
	last := ""
	for {
		if !getConfig().Experimental {
			update(func(s *State) { s.Clip = ClipState{} })
			select {
			case <-clipDo:
			default:
			}
			time.Sleep(time.Second)
			continue
		}
		p, err := startNvidia()
		has := !errors.Is(err, os.ErrNotExist)
		if err == nil {
			err = clipSession(p, clipFolder, replayState)
			p.Close()
		}
		if s := err.Error(); s != last {
			logf("NVIDIA: %s", s)
			last = s
		}
		update(func(s *State) { s.Clip = ClipState{Has: has} })
		select {
		case <-clipDo: // a tap from before must not act later
		default:
		}
		for i := 0; i < 30 && getConfig().Experimental; i++ {
			time.Sleep(time.Second)
		}
	}
}

// tooMany is NVIDIA's answer when it was asked too often.
type tooMany struct{ wait time.Duration }

func (e tooMany) Error() string { return "NVIDIA is busy, try again in " + e.wait.String() }

type nvidia struct {
	w     io.Writer
	lines chan []byte
	n     int
}

func (v *nvidia) ask(method string, params any) (json.RawMessage, error) {
	v.n++
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": v.n, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if _, err = v.w.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	late := time.After(10 * time.Second)
	for {
		select {
		case l, ok := <-v.lines:
			if !ok {
				return nil, errors.New("the NVIDIA App closed the connection")
			}
			var m struct {
				ID     int
				Result json.RawMessage
				Error  *struct {
					Message string
					Data    struct{ RetryAfter int }
				}
			}
			if json.Unmarshal(l, &m) != nil || m.ID != v.n {
				continue
			}
			if m.Error != nil && m.Error.Data.RetryAfter > 0 {
				return nil, tooMany{time.Duration(m.Error.Data.RetryAfter) * time.Second}
			}
			if m.Error != nil {
				return nil, errors.New(m.Error.Message)
			}
			return m.Result, nil
		case <-late:
			return nil, errors.New("no answer from the NVIDIA App")
		}
	}
}

// tool returns an error only when the connection is lost; refused is NVIDIA's own reason.
func (v *nvidia) tool(name string, args any) (data json.RawMessage, refused string, err error) {
	b, err := v.ask("tools/call", map[string]any{"name": name, "arguments": args})
	var busy tooMany
	if errors.As(err, &busy) && busy.wait <= 5*time.Second {
		time.Sleep(busy.wait + 500*time.Millisecond)
		b, err = v.ask("tools/call", map[string]any{"name": name, "arguments": args})
	}
	if errors.As(err, &busy) {
		return nil, busy.Error(), nil
	}
	if err != nil {
		return nil, "", err
	}
	var r struct {
		IsError           bool
		StructuredContent json.RawMessage
		Content           []struct{ Text string }
	}
	json.Unmarshal(b, &r)
	if r.IsError {
		refused = "no reason given"
		if len(r.Content) > 0 && r.Content[0].Text != "" {
			refused = r.Content[0].Text
		}
	}
	return r.StructuredContent, refused, nil
}

// look shows the state from the registry. Asking the NVIDIA App for it is not possible:
// it answers about five questions, then refuses for up to half a minute.
func look(replay func() (on, known bool)) bool {
	on, known := replay()
	update(func(s *State) { s.Clip.Has, s.Clip.Known, s.Clip.On = true, known, on })
	return on
}

func clipSession(p io.ReadWriter, folder func() string, replay func() (on, known bool)) error {
	v := &nvidia{w: p, lines: make(chan []byte)}
	quit := make(chan struct{})
	defer close(quit)
	go func() {
		defer close(v.lines)
		in := bufio.NewScanner(p)
		in.Buffer(nil, 1<<20)
		for in.Scan() {
			select {
			case v.lines <- append([]byte{}, in.Bytes()...):
			case <-quit:
				return
			}
		}
	}()
	if _, err := v.ask("initialize", map[string]any{"protocolVersion": "2024-11-05", "capabilities": struct{}{}, "clientInfo": map[string]string{"name": "Pawnel", "version": "1"}}); err != nil {
		return err
	}
	if _, err := p.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")); err != nil {
		return err
	}
	var clear time.Time
	for {
		if !getConfig().Experimental {
			return errors.New("clips are off")
		}
		look(replay)
		if !clear.IsZero() && time.Now().After(clear) {
			clear = time.Time{}
			update(func(s *State) { s.Clip.Done, s.Clip.Note = false, "" })
		}
		select {
		case a := <-clipDo:
			update(func(s *State) { s.Clip.Busy, s.Clip.Done, s.Clip.Note = true, false, "" })
			note, err := v.do(a, folder, replay)
			update(func(s *State) {
				s.Clip.Busy, s.Clip.Note, s.Clip.Done = false, note, note == "" && a == "clip" && err == nil
			})
			clear = time.Now().Add(clipShown)
			if err != nil {
				return err
			}
			if note != "" {
				logf("NVIDIA %s: %s", a, note)
			}
		case _, ok := <-v.lines:
			if !ok {
				return errors.New("the NVIDIA App closed the connection")
			}
		case <-time.After(clipLook):
		}
	}
}

// do returns an empty note only when it really worked.
func (v *nvidia) do(a string, folder func() string, replay func() (on, known bool)) (note string, err error) {
	args := map[string]any{"action": "save_instant_replay"}
	dir := folder()
	before := clips(dir)
	if a != "clip" {
		args = map[string]any{"action": "toggle_instant_replay", "enable": a == "replay:on"}
	}
	_, refused, err := v.tool("nvapp_overlay_capture", args)
	if err != nil {
		return "", err
	}
	if refused != "" {
		logf("NVIDIA refused: %s", refused)
		if strings.HasPrefix(refused, "NVIDIA is busy") {
			return refused, nil
		}
	}
	if a != "clip" {
		for i := 0; i < 10; i++ {
			if look(replay) == (a == "replay:on") {
				return "", nil
			}
			time.Sleep(400 * time.Millisecond)
		}
		return fmt.Sprintf("NVIDIA did not turn Instant Replay %s", strings.TrimPrefix(a, "replay:")), nil
	}
	if refused != "" {
		return "NVIDIA could not save the clip", nil
	}
	// NVIDIA can say "saved" although it recorded nothing, so only a new file counts.
	for i := 0; i < 24; i++ {
		for f := range clips(dir) {
			if !before[f] {
				return "", nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "No new clip was found", nil
}

func clips(dir string) map[string]bool {
	m := map[string]bool{}
	if dir != "" {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".mp4") {
				m[p] = true
			}
			return nil
		})
	}
	return m
}
