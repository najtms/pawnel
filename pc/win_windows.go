package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	setupapi = syscall.NewLazyDLL("setupapi.dll")
	hiddll   = syscall.NewLazyDLL("hid.dll")
	crypt32  = syscall.NewLazyDLL("crypt32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	oleaut32 = syscall.NewLazyDLL("oleaut32.dll")
)

func w(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// ---- encrypting the config for this Windows user (DPAPI) ----------------

type blob struct {
	n uint32
	p *byte
}

func dpapi(name string, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("empty")
	}
	i, o := blob{uint32(len(in)), &in[0]}, blob{}
	r, _, e := crypt32.NewProc(name).Call(uintptr(unsafe.Pointer(&i)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&o)))
	if r == 0 {
		return nil, e
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(o.p)))
	return append([]byte(nil), unsafe.Slice(o.p, o.n)...), nil
}

func protect(b []byte) ([]byte, error)   { return dpapi("CryptProtectData", b) }
func unprotect(b []byte) ([]byte, error) { return dpapi("CryptUnprotectData", b) }

// ---- opening devices and pipes -----------------------------------------

func openRW(path string) (*os.File, error) {
	// Overlapped: reading and writing at the same time, with time limits.
	h, err := syscall.CreateFile(w(path), syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

func openDiscordPipe() (io.ReadWriteCloser, error) {
	var err error
	for i := 0; i < 10; i++ {
		var f *os.File
		if f, err = openRW(fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i)); err == nil {
			return f, nil
		}
	}
	return nil, err
}

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}
type ifaceData struct {
	size  uint32
	g     guid
	flags uint32
	res   uintptr
}
type hidCaps struct {
	usage, page               uint16
	in, out, feature          uint16
	reserved                  [17]uint16
	nodes                     uint16
	inBtn, inVal, inIdx       uint16
	outBtn, outVal, outIdx    uint16
	featBtn, featVal, featIdx uint16
}

type winHID struct {
	f       *os.File
	in, out int
}

func openHID(vid, pid uint16) (hidDev, error) {
	var g guid
	hiddll.NewProc("HidD_GetHidGuid").Call(uintptr(unsafe.Pointer(&g)))
	set, _, _ := setupapi.NewProc("SetupDiGetClassDevsW").Call(uintptr(unsafe.Pointer(&g)), 0, 0, 0x12)
	if set == ^uintptr(0) || set == 0 {
		return nil, errors.New("device list not available")
	}
	defer setupapi.NewProc("SetupDiDestroyDeviceInfoList").Call(set)
	want := fmt.Sprintf("vid_%04x&pid_%04x", vid, pid)
	found, last := false, error(nil)
	for i := uintptr(0); i < 1000; i++ {
		var d ifaceData
		d.size = uint32(unsafe.Sizeof(d))
		if r, _, _ := setupapi.NewProc("SetupDiEnumDeviceInterfaces").Call(set, 0, uintptr(unsafe.Pointer(&g)), i, uintptr(unsafe.Pointer(&d))); r == 0 {
			break
		}
		var need uint32
		detail := setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
		detail.Call(set, uintptr(unsafe.Pointer(&d)), 0, 0, uintptr(unsafe.Pointer(&need)), 0)
		if need < 6 || need > 8192 {
			continue
		}
		buf := make([]uint32, need/4+2)
		buf[0] = 8 // size of the fixed part on 64-bit Windows
		if r, _, _ := detail.Call(set, uintptr(unsafe.Pointer(&d)), uintptr(unsafe.Pointer(&buf[0])), uintptr(need), 0, 0); r == 0 {
			continue
		}
		u := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[1])), (need-4)/2)
		path := syscall.UTF16ToString(u)
		if !strings.Contains(strings.ToLower(path), want) {
			continue
		}
		found = true
		c, err := caps(path)
		if err != nil {
			last = err
			continue
		}
		if c.page < 0xFF00 || c.in < 8 || c.out < 8 {
			continue
		}
		f, err := openRW(path)
		if err != nil {
			last = err
			continue
		}
		return &winHID{f, int(c.in), int(c.out)}, nil
	}
	if last != nil {
		return nil, fmt.Errorf("found, but it could not be opened: %v", last)
	}
	if found {
		return nil, errors.New("found, but without a battery channel")
	}
	return nil, errors.New("not plugged in")
}

func caps(path string) (c hidCaps, err error) {
	h, err := syscall.CreateFile(w(path), 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return c, err
	}
	defer syscall.CloseHandle(h)
	var pp uintptr
	if r, _, e := hiddll.NewProc("HidD_GetPreparsedData").Call(uintptr(h), uintptr(unsafe.Pointer(&pp))); r&0xFF == 0 {
		return c, e
	}
	defer hiddll.NewProc("HidD_FreePreparsedData").Call(pp)
	if r, _, _ := hiddll.NewProc("HidP_GetCaps").Call(pp, uintptr(unsafe.Pointer(&c))); uint32(r) != 0x110000 {
		return c, errors.New("no device details")
	}
	return c, nil
}

func (d *winHID) Close() error { return d.f.Close() }

func (d *winHID) ask(req []byte, wait time.Duration, match func([]byte) bool) ([]byte, error) {
	out := make([]byte, d.out)
	copy(out, req)
	end := time.Now().Add(wait)
	d.f.SetDeadline(end)
	if _, err := d.f.Write(out); err != nil {
		return nil, err
	}
	for time.Now().Before(end) {
		in := make([]byte, d.in)
		n, err := d.f.Read(in)
		if err != nil {
			return nil, err
		}
		if match(in[:n]) {
			return in[:n], nil
		}
	}
	return nil, os.ErrDeadlineExceeded
}

// ---- keyboard shortcuts for Discord (only if switched on) ---------------

func discordKeys(a string) {
	key := uintptr('M')
	if a == "deaf" {
		key = 'D'
	}
	ev := user32.NewProc("keybd_event")
	for _, k := range []uintptr{0x11, 0x10, key} {
		ev.Call(k, 0, 0, 0)
	}
	time.Sleep(40 * time.Millisecond)
	for _, k := range []uintptr{key, 0x10, 0x11} {
		ev.Call(k, 0, 2, 0)
	}
}

// ---- Discord's share window: choose the whole screen --------------------

// discordPickScreen presses "Screen 1" in the window Discord opens when it sees no game.
// shortcut: English Discord and its first screen only, read the names from settings when that is not enough.
func discordPickScreen() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ui := newUI()
	if ui == nil {
		return
	}
	defer ui.free()
	opened, start := false, time.Now()
	var raise, back func()
	for time.Since(start) < 12*time.Second && !getState().Discord.Sharing {
		found := pickScreen(ui)
		if opened && !found && time.Since(start) > 3*time.Second {
			break // closed by the user
		}
		// Discord does not draw while it is minimized or covered, so its share window waits too.
		// Without a share window in sight, first give a game the time to start sharing.
		if raise == nil && (opened || time.Since(start) > 2*time.Second) {
			raise, back = showDiscord()
			defer back()
		}
		if raise != nil {
			raise()
		}
		opened = opened || found
		time.Sleep(200 * time.Millisecond)
	}
	if !getState().Discord.Sharing {
		logf("Discord did not start sharing the screen")
	}
}

func discordWindows() (hs []uintptr) {
	class := w("Chrome_WidgetWin_1")
	for h := uintptr(0); ; {
		h, _, _ = user32.NewProc("FindWindowExW").Call(0, h, uintptr(unsafe.Pointer(class)), 0)
		if h == 0 {
			return hs
		}
		var pid uint32
		pGetPid.Call(h, uintptr(unsafe.Pointer(&pid)))
		if strings.EqualFold(filepath.Base(exeOf(pid)), "Discord.exe") {
			hs = append(hs, h)
		}
	}
}

// showDiscord makes Discord visible without giving it the keyboard.
// raise puts it in front and must be repeated, because Windows can ignore it; back undoes everything.
func showDiscord() (raise, back func()) {
	show, pos, style := user32.NewProc("ShowWindow"), user32.NewProc("SetWindowPos"), user32.NewProc("GetWindowLongW")
	const stay = 0x213 // same size, same place, not active
	for _, h := range discordWindows() {
		b := make([]uint16, 300)
		pGetText.Call(h, uintptr(unsafe.Pointer(&b[0])), 300)
		if !strings.HasSuffix(syscall.UTF16ToString(b), "Discord") {
			continue
		}
		above, _, _ := user32.NewProc("GetWindow").Call(h, 3)
		visible, _, _ := user32.NewProc("IsWindowVisible").Call(h)
		small, _, _ := user32.NewProc("IsIconic").Call(h)
		// Discord only notices that it can be seen again when it comes back from minimized.
		show.Call(h, 7)
		show.Call(h, 4)
		raise = func() {
			if x, _, _ := style.Call(h, ^uintptr(19)); x&8 == 0 {
				pos.Call(h, ^uintptr(0), 0, 0, 0, 0, stay)
			}
		}
		return raise, func() {
			pos.Call(h, ^uintptr(1), 0, 0, 0, 0, stay)
			if x, _, _ := style.Call(above, ^uintptr(19)); above != 0 && x&8 == 0 { // 8: that window is always on top
				pos.Call(h, above, 0, 0, 0, 0, stay)
			}
			if small != 0 {
				show.Call(h, 7)
			} else if visible == 0 {
				show.Call(h, 0)
			}
		}
	}
	return func() {}, func() {}
}

// pickScreen does the next step in Discord's share window, if it is open.
func pickScreen(ui *com) bool {
	for _, h := range discordWindows() {
		var win *com
		if !ui.call(6, h, uintptr(unsafe.Pointer(&win))) || win == nil {
			continue
		}
		box := ui.first(win, 30003, variant{kind: 3, val: 50032}) // control type: window
		win.free()
		if box == nil {
			continue
		}
		tab := ui.named(box, "Entire Screen", 10010, &iidSelect)
		if tab != nil {
			var on int32
			if tab.call(6, uintptr(unsafe.Pointer(&on))); on == 0 {
				tab.call(3)
			} else if b := ui.named(box, "Screen 1", 10000, &iidInvoke); b != nil {
				b.call(3)
				b.free()
			}
			tab.free()
		}
		box.free()
		if tab != nil {
			return true
		}
	}
	return false
}

// first finds the first element inside e whose property has this value.
func (ui *com) first(e *com, prop uintptr, v variant) (x *com) {
	var c *com
	if ui.call(23, prop, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&c))) && c != nil {
		e.call(5, 4, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&x)))
		c.free()
	}
	return x
}

// ---- Discord's window for a ringing call --------------------------------

// shortcut: English Discord only, like pickScreen. The names are not checked with a real call yet.
var (
	callYes = []string{"Accept", "Accept Call", "Answer", "Join Call"}
	callNo  = []string{"Decline", "Decline Call"}
)

// button finds the first button with one of these names inside e.
func (ui *com) button(e *com, names []string) (x *com) {
	kind := variant{kind: 3, val: 50000}
	var isButton *com
	if !ui.call(23, 30003, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&isButton))) || isButton == nil {
		return nil
	}
	defer isButton.free()
	for _, n := range names {
		s, _, _ := oleaut32.NewProc("SysAllocString").Call(uintptr(unsafe.Pointer(w(n))))
		v := variant{kind: 8, val: int64(s)}
		var isNamed, both *com
		if ui.call(23, 30005, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&isNamed))) && isNamed != nil {
			if ui.call(25, uintptr(unsafe.Pointer(isNamed)), uintptr(unsafe.Pointer(isButton)), uintptr(unsafe.Pointer(&both))) && both != nil {
				e.call(5, 4, uintptr(unsafe.Pointer(both)), uintptr(unsafe.Pointer(&x)))
				both.free()
			}
			isNamed.free()
		}
		oleaut32.NewProc("SysFreeString").Call(s)
		if x != nil {
			return x
		}
	}
	return nil
}

// texts returns the first 12 pieces of text inside e.
func (ui *com) texts(e *com) (out []string) {
	kind := variant{kind: 3, val: 50020}
	var c, list *com
	if !ui.call(23, 30003, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&c))) || c == nil {
		return nil
	}
	defer c.free()
	if !e.call(6, 4, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&list))) || list == nil {
		return nil
	}
	defer list.free()
	var n int32
	list.call(3, uintptr(unsafe.Pointer(&n)))
	for i := int32(0); i < min(n, 12); i++ {
		var x *com
		if !list.call(4, uintptr(i), uintptr(unsafe.Pointer(&x))) || x == nil {
			continue
		}
		var s *uint16
		if x.call(23, uintptr(unsafe.Pointer(&s))) && s != nil {
			size, _, _ := oleaut32.NewProc("SysStringLen").Call(uintptr(unsafe.Pointer(s)))
			out = append(out, strings.TrimSpace(syscall.UTF16ToString(unsafe.Slice(s, size))))
			oleaut32.NewProc("SysFreeString").Call(uintptr(unsafe.Pointer(s)))
		}
		x.free()
	}
	return out
}

// findCall looks for a Decline button that has an answer button and the words "Incoming Call" around it.
// All three are needed: a bot's message can have the same buttons.
func findCall(ui *com, h uintptr) (name string, yes, no *com) {
	var win, walk *com
	if !ui.call(6, h, uintptr(unsafe.Pointer(&win))) || win == nil {
		return
	}
	defer win.free()
	if no = ui.button(win, callNo); no == nil {
		return
	}
	if !ui.call(14, uintptr(unsafe.Pointer(&walk))) || walk == nil {
		no.free()
		return "", nil, nil
	}
	defer walk.free()
	for e, i := no, 0; i < 6; i++ {
		var up *com
		walk.call(3, uintptr(unsafe.Pointer(e)), uintptr(unsafe.Pointer(&up)))
		if e != no {
			e.free()
		}
		if e = up; e == nil {
			break
		}
		ringing := false
		name = ""
		for _, t := range ui.texts(e) {
			if strings.Contains(strings.ToLower(t), "incoming") {
				ringing = true
			} else if name == "" && t != "" && !slices.Contains(callYes, t) && !slices.Contains(callNo, t) {
				name = t
			}
		}
		if ringing {
			yes = ui.button(e, callYes)
		}
		if yes != nil && (name != "" || i == 5) {
			e.free()
			return name, yes, no
		}
		if yes != nil {
			yes.free()
			yes = nil
		}
		if i == 5 {
			e.free()
		}
	}
	no.free()
	return "", nil, nil
}

// callFinder needs a locked thread.
func callFinder() (find func() (string, bool), stop func()) {
	ui := newUI()
	if ui == nil {
		return func() (string, bool) { return "", false }, func() {}
	}
	return func() (string, bool) {
		for _, h := range discordWindows() {
			if name, yes, no := findCall(ui, h); no != nil {
				yes.free()
				no.free()
				return name, true
			}
		}
		return "", false
	}, func() { ui.free() }
}

// pressCall presses Discord's own button and says if it could.
func pressCall(answer bool) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ui := newUI()
	if ui == nil {
		return false
	}
	defer ui.free()
	for _, h := range discordWindows() {
		if pressIn(ui, h, answer) {
			return true
		}
	}
	return false
}

func pressIn(ui *com, h uintptr, answer bool) (ok bool) {
	_, yes, no := findCall(ui, h)
	if no == nil {
		return false
	}
	defer yes.free()
	defer no.free()
	b := no
	if answer {
		b = yes
	}
	var p *com
	if b.call(14, 10000, uintptr(unsafe.Pointer(&iidInvoke)), uintptr(unsafe.Pointer(&p))) && p != nil {
		ok = p.call(3)
		p.free()
	}
	return ok
}

// named finds an element by its name and returns the wanted way to control it.
func (ui *com) named(e *com, name string, pattern uintptr, iid *guid) (p *com) {
	s, _, _ := oleaut32.NewProc("SysAllocString").Call(uintptr(unsafe.Pointer(w(name))))
	defer oleaut32.NewProc("SysFreeString").Call(s)
	if x := ui.first(e, 30005, variant{kind: 8, val: int64(s)}); x != nil {
		x.call(14, pattern, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p)))
		x.free()
	}
	return p
}

// ---- Spotify: song from its window title, buttons as media commands -----

var (
	spMu   sync.Mutex
	spHwnd uintptr
	spPids = map[uint32]bool{}
	spHits []spWin
	spProc = syscall.NewCallback(func(h, _ uintptr) uintptr {
		var pid uint32
		pGetPid.Call(h, uintptr(unsafe.Pointer(&pid)))
		is, ok := spPids[pid]
		if !ok {
			is = strings.EqualFold(filepath.Base(exeOf(pid)), "Spotify.exe")
			spPids[pid] = is
		}
		if is {
			b := make([]uint16, 600)
			n, _, _ := pGetText.Call(h, uintptr(unsafe.Pointer(&b[0])), 600)
			c := make([]uint16, 80)
			pGetClass.Call(h, uintptr(unsafe.Pointer(&c[0])), 80)
			if n > 0 && strings.HasPrefix(syscall.UTF16ToString(c), "Chrome_WidgetWin") {
				spHits = append(spHits, spWin{h, syscall.UTF16ToString(b)})
			}
		}
		return 1
	})
	pGetPid   = user32.NewProc("GetWindowThreadProcessId")
	pGetText  = user32.NewProc("GetWindowTextW")
	pGetClass = user32.NewProc("GetClassNameW")
	pEnum     = user32.NewProc("EnumWindows")
)

type spWin struct {
	h uintptr
	t string
}

func exeOf(pid uint32) string {
	h, err := syscall.OpenProcess(0x1000, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	b := make([]uint16, 1024)
	n := uint32(len(b))
	r, _, _ := kernel32.NewProc("QueryFullProcessImageNameW").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(b[:n])
}

func spotifyLoop() {
	go volumeLoop()
	for i := 0; ; i++ {
		spMu.Lock()
		if i%30 == 0 {
			clear(spPids) // Windows can give an old number to a new program
		}
		spHits = nil
		pEnum.Call(spProc, 0)
		best := spWin{}
		for _, x := range spHits {
			if best.h == 0 || (strings.Contains(x.t, " - ") && !strings.Contains(best.t, " - ")) {
				best = x
			}
		}
		spHwnd = best.h
		spMu.Unlock()
		update(func(s *State) { s.Spotify = spotifyFrom(best.t, s.Spotify) })
		time.Sleep(time.Second)
	}
}

func spotifyCommand(a string) {
	spMu.Lock()
	h := spHwnd
	spMu.Unlock()
	c := map[string]uintptr{"next": 11, "prev": 12, "play": 14}[a]
	if h != 0 && c != 0 {
		user32.NewProc("PostMessageW").Call(h, 0x319, h, c<<16)
	}
}

// ---- Spotify volume: the slider inside Spotify, moved as a screen reader would

type com struct{ vt *[64]uintptr }

func (c *com) call(i int, a ...uintptr) bool {
	r, _, _ := syscall.SyscallN(c.vt[i], append([]uintptr{uintptr(unsafe.Pointer(c))}, a...)...)
	return int32(r) >= 0
}
func (c *com) free() { c.call(2) }

func (c *com) number(i int) (f float64, ok bool) {
	ok = c.call(i, uintptr(unsafe.Pointer(&f)))
	return f, ok
}

type variant struct {
	kind uint64
	val  int64
	_    uint64
}

var (
	volSet   = make(chan int, 1)
	clsUI    = guid{0xE22AD333, 0xB25F, 0x460C, [8]byte{0x83, 0xD0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xC9}}
	iidUI2   = guid{0x34723AFF, 0x0C9D, 0x49D0, [8]byte{0x98, 0x96, 0x7A, 0xB5, 0x2D, 0xF8, 0xCD, 0x8A}}
	iidRange = guid{0x59213F4F, 0x7346, 0x49E5, [8]byte{0xB1, 0x20, 0x80, 0x55, 0x59, 0x87, 0xA1, 0x48}}

	iidSelect = guid{0xA8EFA66A, 0x0FDA, 0x421A, [8]byte{0x91, 0x94, 0x38, 0x02, 0x1F, 0x35, 0x78, 0xEA}}
	iidInvoke = guid{0xFB377FBE, 0x8EA6, 0x46D5, [8]byte{0x9C, 0x73, 0x64, 0x99, 0x64, 0x2D, 0x30, 0x59}}
)

// spotifyVolume asks for a volume of 0-100; only the newest one waits.
func spotifyVolume(n int) {
	select {
	case <-volSet:
	default:
	}
	volSet <- n
}

// newUI needs a locked thread.
func newUI() (ui *com) {
	ole32.NewProc("CoInitializeEx").Call(0, 0)
	ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsUI)), 0, 1, uintptr(unsafe.Pointer(&iidUI2)), uintptr(unsafe.Pointer(&ui)))
	// AutoSetFocus off: otherwise every change brings Spotify in front of a game
	if ui == nil || !ui.call(59, 0) {
		logf("controlling other programs is not available on this Windows")
		return nil
	}
	return ui
}

func volumeLoop() {
	runtime.LockOSThread()
	ui := newUI()
	if ui == nil {
		return
	}
	var sliders *com
	kind := variant{kind: 3, val: 50015} // control type: slider
	if !ui.call(23, 30003, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&sliders))) {
		return
	}
	var vol *com
	var at uintptr
	want, again := -1, 0 // not confirmed by Spotify yet
	for {
		set := -1
		select {
		case set = <-volSet:
			set = (set + 5) / 10 * 10 // Spotify's slider has steps of 10
			want, again = set, 4
		case <-time.After(time.Second):
		}
		spMu.Lock()
		h := spHwnd
		spMu.Unlock()
		var now *int
		for try := 0; try < 2 && now == nil && h != 0; try++ { // again if Spotify made a new slider
			if vol == nil || h != at {
				if vol != nil {
					vol.free()
				}
				vol, at = findVolume(ui, sliders, h), h
			}
			if vol == nil {
				break
			}
			if set >= 0 {
				if vol.call(3, uintptr(math.Float64bits(float64(set)/100))) {
					now = &set
				}
			} else if f, ok := vol.number(4); ok {
				n := int(math.Round(f * 100))
				if n == want || again == 0 {
					want = -1
				}
				if want >= 0 {
					// a minimized Spotify reports the old volume until it is asked again
					again--
					n = want
					vol.call(3, uintptr(math.Float64bits(float64(n)/100)))
				}
				now = &n
			}
			if now == nil {
				vol.free()
				vol = nil
			}
		}
		update(func(s *State) { s.Spotify.Vol = now })
	}
}

// findVolume knows the slider by its range, 0 to 1, because its name changes with the language.
func findVolume(ui, sliders *com, h uintptr) *com {
	var win, list *com
	if !ui.call(6, h, uintptr(unsafe.Pointer(&win))) || win == nil {
		return nil
	}
	defer win.free()
	if !win.call(6, 4, uintptr(unsafe.Pointer(sliders)), uintptr(unsafe.Pointer(&list))) || list == nil {
		return nil
	}
	defer list.free()
	var n int32
	list.call(3, uintptr(unsafe.Pointer(&n)))
	for i := int32(0); i < n; i++ {
		var e, r *com
		if !list.call(4, uintptr(i), uintptr(unsafe.Pointer(&e))) || e == nil {
			continue
		}
		e.call(14, 10003, uintptr(unsafe.Pointer(&iidRange)), uintptr(unsafe.Pointer(&r)))
		e.free()
		if r == nil {
			continue
		}
		top, ok := r.number(6)
		step, ok2 := r.number(9)
		if ok && ok2 && top == 1 && step < 1 {
			return r
		}
		r.free()
	}
	return nil
}

// ---- NVIDIA App ----------------------------------------------------------

type program struct {
	io.Reader
	io.WriteCloser
	c *exec.Cmd
}

func (p program) Close() error {
	p.WriteCloser.Close()
	p.c.Process.Kill()
	return p.c.Wait()
}

func startNvidia() (io.ReadWriteCloser, error) {
	exe := filepath.Join(os.Getenv("ProgramFiles"), `NVIDIA Corporation\NVIDIA App\McpServer\NvAppMcpServer.exe`)
	if _, err := os.Stat(exe); err != nil {
		return nil, err
	}
	c := exec.Command(exe)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // no console window
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = c.Start(); err != nil {
		return nil, err
	}
	return program{out, in, c}, nil
}

// nvidiaValue reads one of ShadowPlay's settings into b and returns its size, 0 if there is none.
func nvidiaValue(name string, b unsafe.Pointer, size int) uint32 {
	n := uint32(size)
	r, _, _ := advapi32.NewProc("RegGetValueW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(w(`Software\NVIDIA Corporation\Global\ShadowPlay\NVSPCAPS`))),
		uintptr(unsafe.Pointer(w(name))), 0xFFFF, 0, uintptr(b), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return 0
	}
	return n
}

// clipFolder is where the NVIDIA App saves its videos.
func clipFolder() string {
	b := make([]uint16, 1024)
	if nvidiaValue("DefaultPathW", unsafe.Pointer(&b[0]), len(b)*2) == 0 {
		logf("NVIDIA's video folder is not known")
		return ""
	}
	return syscall.UTF16ToString(b)
}

// replayState is Instant Replay's own on/off value. The name is NVIDIA's; it changes at once.
func replayState() (on, known bool) {
	var v uint32
	n := nvidiaValue("{1B1D3DAA-601D-49E5-8508-81736CA28C6D}", unsafe.Pointer(&v), 4)
	return v != 0, n == 4
}

// ---- start with Windows -------------------------------------------------

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostart() bool {
	var n uint32
	r, _, _ := advapi32.NewProc("RegGetValueW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(w(runKey))),
		uintptr(unsafe.Pointer(w("PCPanel"))), 2, 0, 0, uintptr(unsafe.Pointer(&n)))
	return r == 0
}

func setAutostart(on bool) error {
	var r uintptr
	if on {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		v, _ := syscall.UTF16FromString(`"` + exe + `" -quiet`)
		r, _, _ = advapi32.NewProc("RegSetKeyValueW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(w(runKey))),
			uintptr(unsafe.Pointer(w("PCPanel"))), 1, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	} else if autostart() {
		r, _, _ = advapi32.NewProc("RegDeleteKeyValueW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(w(runKey))),
			uintptr(unsafe.Pointer(w("PCPanel"))))
	}
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

// ---- tray icon, shutdown and sleep --------------------------------------

type wndClass struct {
	size, style            uint32
	proc                   uintptr
	clsExtra, wndExtra     int32
	inst, icon, cursor, bg uintptr
	menu, name             *uint16
	small                  uintptr
}
type notifyIcon struct {
	size        uint32
	hwnd        uintptr
	id, flags   uint32
	msg         uint32
	icon        uintptr
	tip         [128]uint16
	state, mask uint32
	info        [256]uint16
	version     uint32
	infoTitle   [64]uint16
	infoFlags   uint32
	g           guid
	balloon     uintptr
}
type winMsg struct {
	hwnd    uintptr
	msg     uint32
	wp, lp  uintptr
	time    uint32
	x, y    int32
	private uint32
}

const trayMsg = 0x8001

func messageBox(s string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(w(s))), uintptr(unsafe.Pointer(w("Pawnel"))), 0x40)
}

func openBrowser(u string) {
	shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(w("open"))), uintptr(unsafe.Pointer(w(u))), 0, 0, 1)
}

func onlyOne() bool {
	_, _, e := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(w(`Local\PCPanelRunning`))))
	return e != syscall.ERROR_ALREADY_EXISTS
}

func runUI(setup func()) {
	runtime.LockOSThread()
	def := user32.NewProc("DefWindowProcW")
	inst, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	ico := iconPNG()
	icon, _, _ := user32.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&ico[0])), uintptr(len(ico)), 1, 0x30000, 32, 32, 0)
	var ni notifyIcon
	notify := shell32.NewProc("Shell_NotifyIconW")
	restart, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(w("TaskbarCreated"))))
	proc := syscall.NewCallback(func(h, m, wp, lp uintptr) uintptr {
		switch {
		case m == trayMsg && (lp&0xFFFF == 0x202 || lp&0xFFFF == 0x203):
			go setup()
			return 0
		case m == trayMsg && lp&0xFFFF == 0x205:
			menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
			add := user32.NewProc("AppendMenuW")
			add.Call(menu, 0, 1, uintptr(unsafe.Pointer(w("Open setup"))))
			f := uintptr(0)
			if autostart() {
				f = 8
			}
			add.Call(menu, f, 2, uintptr(unsafe.Pointer(w("Start with Windows"))))
			add.Call(menu, 0x800, 0, 0)
			add.Call(menu, 0, 3, uintptr(unsafe.Pointer(w("Exit"))))
			var p struct{ x, y int32 }
			user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
			user32.NewProc("SetForegroundWindow").Call(h)
			c, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x100|0x2, uintptr(p.x), uintptr(p.y), 0, h, 0)
			user32.NewProc("DestroyMenu").Call(menu)
			switch c {
			case 1:
				go setup()
			case 2:
				if err := setAutostart(!autostart()); err != nil {
					logf("start with Windows: %v", err)
				}
			case 3:
				user32.NewProc("DestroyWindow").Call(h)
			}
			return 0
		case m == restart && restart != 0:
			notify.Call(0, uintptr(unsafe.Pointer(&ni)))
			return 0
		case m == 0x11: // Windows asks if it can shut down
			return 1
		case m == 0x16: // it does
			if wp != 0 {
				sayBye("shutdown")
			}
			return 0
		case m == 0x218: // power
			switch wp {
			case 4:
				sayBye("sleep")
			case 7, 0x12:
				wakeSoon()
			}
			return 1
		case m == 2:
			notify.Call(2, uintptr(unsafe.Pointer(&ni)))
			user32.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		r, _, _ := def.Call(h, m, wp, lp)
		return r
	})
	wc := wndClass{proc: proc, inst: inst, name: w("PCPanelWindow")}
	wc.size = uint32(unsafe.Sizeof(wc))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	h, _, e := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wc.name)), uintptr(unsafe.Pointer(w("Pawnel"))), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if h == 0 {
		messageBox("Pawnel could not start: " + e.Error())
		return
	}
	ni = notifyIcon{hwnd: h, id: 1, flags: 7, msg: trayMsg, icon: icon}
	ni.size = uint32(unsafe.Sizeof(ni))
	copy(ni.tip[:], syscall.StringToUTF16("Pawnel"))
	notify.Call(0, uintptr(unsafe.Pointer(&ni)))
	var m winMsg
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	sayBye("exit")
}
