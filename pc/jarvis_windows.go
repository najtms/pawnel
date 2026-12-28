package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// Speech recognition with Vosk (Apache 2.0), from the "voice" folder next to Pawnel.exe.
// Windows' own engine understood 0 of 14 sentences in a real voice, Vosk all 14.

const soundRate = 16000

func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

func cstr(s string) uintptr { p, _ := syscall.BytePtrFromString(s); return ptr(p) }

type ears struct {
	dll        *syscall.DLL
	model, rec uintptr
	before     []byte // the last sound before speech
	quiet      int    // how many quiet pieces in a row
}

func (e *ears) call(name string, a ...uintptr) uintptr {
	p, err := e.dll.FindProc("vosk_" + name)
	if err != nil {
		return 0
	}
	r, _, _ := p.Call(a...)
	return r
}

// shortcut: Vosk can't open a model in a folder with letters outside the Windows code page, move it if that happens.
func newEars(dir string) (*ears, error) {
	missing := errors.New(`the "voice" folder is missing next to the Pawnel program. It is an extra download on the release page`)
	if _, err := os.Stat(filepath.Join(dir, "model")); err != nil {
		return nil, missing
	}
	// 8: look for its other files in its own folder
	h, _, _ := kernel32.NewProc("LoadLibraryExW").Call(ptr(w(filepath.Join(dir, "libvosk.dll"))), 0, 8)
	if h == 0 {
		return nil, missing
	}
	e := &ears{dll: &syscall.DLL{Name: "libvosk.dll", Handle: syscall.Handle(h)}}
	e.call("set_log_level", ^uintptr(0))
	if e.model = e.call("model_new", cstr(filepath.Join(dir, "model"))); e.model == 0 {
		return nil, errors.New("the voice model can't be opened")
	}
	if e.rec = e.call("recognizer_new_grm", e.model, uintptr(math.Float32bits(soundRate)), cstr(grammar())); e.rec == 0 {
		e.close()
		return nil, errors.New("the voice commands could not be loaded")
	}
	e.call("recognizer_set_words", e.rec, 1)
	return e, nil
}

func (e *ears) close() {
	if e.rec != 0 {
		e.call("recognizer_free", e.rec)
	}
	e.call("model_free", e.model)
}

// feed takes a tenth of a second and returns a sentence when one has ended.
func (e *ears) feed(b []byte) (text string, sure float32) {
	if len(b) < 2 {
		return "", 0
	}
	loud := false
	for i := 0; i+1 < len(b); i += 2 {
		if v := int16(uint16(b[i]) | uint16(b[i+1])<<8); v > 150 || v < -150 {
			loud = true
			break
		}
	}
	if loud {
		e.quiet = 0
	} else if e.quiet++; e.quiet > 20 { // two quiet seconds: nothing to work on
		e.before = append(e.before[:0], b...)
		return "", 0
	}
	if len(e.before) > 0 {
		e.call("recognizer_accept_waveform", e.rec, ptr(&e.before[0]), uintptr(len(e.before)))
		e.before = e.before[:0]
	}
	if int32(e.call("recognizer_accept_waveform", e.rec, ptr(&b[0]), uintptr(len(b)))) != 1 {
		return "", 0
	}
	p := e.call("recognizer_result", e.rec)
	var r struct {
		Text   string
		Result []struct{ Conf float32 }
	}
	if p == 0 || json.Unmarshal(cbytes(p), &r) != nil {
		return "", 0
	}
	sure = 1
	for _, x := range r.Result {
		sure = min(sure, x.Conf)
	}
	return r.Text, sure
}

func cbytes(p uintptr) []byte {
	n, _, _ := kernel32.NewProc("lstrlenA").Call(p)
	b := make([]byte, n+1)
	kernel32.NewProc("RtlMoveMemory").Call(ptr(&b[0]), p, n)
	return b[:n]
}

type waveHeader struct {
	data        *byte
	size, got   uint32
	_           uintptr
	flags, loop uint32
	_, _        uintptr
}

// listen hears sentences from the default microphone until on is false.
func listen(on func() bool, hit func(text string, sure float32)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	e, err := newEars(filepath.Join(filepath.Dir(exe), "voice"))
	if err != nil {
		return err
	}
	defer e.close()
	winmm := syscall.NewLazyDLL("winmm.dll")
	call := func(name string, a ...uintptr) bool { r, _, _ := winmm.NewProc(name).Call(a...); return r == 0 }

	const piece = soundRate / 10 * 2
	const headerSize = unsafe.Sizeof(waveHeader{})
	format := struct {
		kind, channels    uint16
		rate, bytes       uint32
		align, bits, more uint16
	}{1, 1, soundRate, soundRate * 2, 2, 16, 0}
	var mic uintptr
	if !call("waveInOpen", ptr(&mic), 0xFFFFFFFF, ptr(&format), 0, 0, 0) {
		return errors.New("no microphone, or Windows does not allow it")
	}
	defer call("waveInClose", mic)
	var pin runtime.Pinner // Windows writes to these while Go runs
	defer pin.Unpin()
	heads := make([]*waveHeader, 8)
	for i := range heads {
		b := make([]byte, piece)
		h := &waveHeader{data: &b[0], size: piece}
		pin.Pin(&b[0])
		pin.Pin(h)
		heads[i] = h
		if !call("waveInPrepareHeader", mic, ptr(h), headerSize) || !call("waveInAddBuffer", mic, ptr(h), headerSize) {
			return errors.New("the microphone can't be used")
		}
	}
	defer func() {
		call("waveInReset", mic)
		for _, h := range heads {
			call("waveInUnprepareHeader", mic, ptr(h), headerSize)
		}
	}()
	if !call("waveInStart", mic) {
		return errors.New("the microphone did not start")
	}
	name := ""
	var id, flags uint32
	var caps [80]byte // WAVEINCAPSW: the name is 32 letters from byte 8. 0x2015: which one is the default
	if call("waveInMessage", 0xFFFFFFFF, 0x2015, ptr(&id), ptr(&flags)) && call("waveInGetDevCapsW", uintptr(id), ptr(&caps[0]), uintptr(len(caps))) {
		name = syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&caps[8])), 32))
	}
	setListening(func(l *Listening) { l.On, l.Mic, l.Note = true, name, "" })

	last := time.Now()
	for i := 0; on(); {
		h := heads[i]
		if h.flags&1 == 0 { // not full yet
			if time.Since(last) > 5*time.Second {
				return errors.New("the microphone stopped")
			}
			time.Sleep(25 * time.Millisecond)
			continue
		}
		last = time.Now()
		if text, sure := e.feed(unsafe.Slice(h.data, h.got)); text != "" {
			hit(text, sure)
		}
		h.flags &^= 1
		if !call("waveInAddBuffer", mic, ptr(h), headerSize) {
			return errors.New("the microphone stopped")
		}
		i = (i + 1) % len(heads)
	}
	return nil
}
