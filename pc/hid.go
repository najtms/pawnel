package main

import (
	"fmt"
	"time"
)

// Battery questions for the two HyperX devices. They only read; no setting changes.
// Command numbers found with the help of hyper2-tray, HyperHeadset and HyperXWM, see THIRD-PARTY-NOTICES.md.
//   Mouse   Pulsefire Haste 2 Wireless 03F0:0F98 (0D97 on its cable)
//           52 01 -> 53 01 <linked>;  50 02 -> 51 02 <percent> <1 charging, 2 full>
//   Headset Cloud III Wireless 03F0:05B7
//           66 82 -> 66 82 <connected>;  66 89 -> 66 89 <mV hi> <mV lo> <percent>
//           66 8A -> 66 8A <0 no, 1 charging, 2 full>

type hidDev interface {
	// ask sends the bytes and returns the first report that match accepts.
	ask(req []byte, wait time.Duration, match func([]byte) bool) ([]byte, error)
	Close() error
}

func starts(p ...byte) func([]byte) bool {
	return func(b []byte) bool {
		if len(b) < len(p)+3 {
			return false
		}
		for i := range p {
			if b[i] != p[i] {
				return false
			}
		}
		return true
	}
}

func readMouse(open func(vid, pid uint16) (hidDev, error)) Battery {
	d, err := open(0x03F0, 0x0D97) // on the cable
	if err != nil {
		if d, err = open(0x03F0, 0x0F98); err != nil {
			return Battery{Note: err.Error()}
		}
	}
	defer d.Close()
	if b, err := d.ask([]byte{0x52, 1}, time.Second, starts(0x53, 1)); err == nil && b[2] == 0 {
		return Battery{Known: true, Note: "switched off"}
	}
	for i := 0; i < 4; i++ {
		var b []byte
		b, err = d.ask([]byte{0x50, 2}, time.Second, starts(0x51, 2))
		if err == nil && b[2] <= 100 {
			return Battery{Known: true, On: true, Pct: int(b[2]), Charging: b[3] == 1 || b[3] == 2,
				Note: fmt.Sprintf("answer % x", b[:6])}
		}
	}
	return Battery{Note: "no battery answer"}
}

func readHeadset(open func(vid, pid uint16) (hidDev, error)) Battery {
	d, err := open(0x03F0, 0x05B7)
	if err != nil {
		return Battery{Note: err.Error()}
	}
	defer d.Close()
	if b, err := d.ask([]byte{0x66, 0x82}, time.Second, starts(0x66, 0x82)); err == nil && b[2] != 1 {
		return Battery{Known: true, Note: "switched off"}
	}
	b, err := d.ask([]byte{0x66, 0x89}, time.Second, func(b []byte) bool {
		return len(b) > 5 && b[0] == 0x66 && (b[1] == 0x89 || b[1] == 0x0D)
	})
	if err != nil {
		return Battery{Note: "no battery answer"}
	}
	if (b[2] == 0 && b[3] == 0) || b[4] > 100 {
		return Battery{Note: fmt.Sprintf("no reading, answer % x", b[:6])}
	}
	out := Battery{Known: true, On: true, Pct: int(b[4]), Note: fmt.Sprintf("answer % x", b[:6])}
	if c, err := d.ask([]byte{0x66, 0x8A}, time.Second, starts(0x66, 0x8A)); err == nil {
		out.Charging = c[2] == 1 || c[2] == 2
	}
	return out
}

var batteryNow = make(chan struct{}, 1)

func batteryLoop() {
	for {
		h := readHeadset(openHID)
		m := readMouse(openHID)
		old := getState()
		// The mouse shows a wrong level for some seconds after it is switched on.
		again := m.On && !old.Mouse.On && old.Mouse.Known
		if again {
			m = old.Mouse
		}
		update(func(s *State) { s.Headset, s.Mouse = keep(s.Headset, h), keep(s.Mouse, m) })
		d := time.Minute
		if again {
			d = 8 * time.Second
			time.Sleep(d)
			m = readMouse(openHID)
			update(func(s *State) { s.Mouse = keep(s.Mouse, m) })
			d = time.Minute
		}
		select {
		case <-batteryNow:
		case <-time.After(d):
		}
	}
}

// keep shows the last level when one question fails.
func keep(old, now Battery) Battery {
	if !now.Known && old.Known && now.Note == "no battery answer" {
		old.Note = "last known level"
		return old
	}
	return now
}
