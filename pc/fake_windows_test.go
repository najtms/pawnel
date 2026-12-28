package main

import (
	"io"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func fakePipe(t *testing.T) func() io.ReadWriteCloser {
	mk := func() uintptr {
		h, _, e := kernel32.NewProc("CreateNamedPipeW").Call(uintptr(unsafe.Pointer(w(`\\.\pipe\discord-ipc-0`))), 3|0x40000000, 0, 255, 65536, 65536, 0, 0)
		if h == ^uintptr(0) {
			t.Fatal(e)
		}
		return h
	}
	h := mk()
	return func() io.ReadWriteCloser {
		ev, _, _ := kernel32.NewProc("CreateEventW").Call(0, 1, 0, 0)
		o := syscall.Overlapped{HEvent: syscall.Handle(ev)}
		r, _, e := kernel32.NewProc("ConnectNamedPipe").Call(h, uintptr(unsafe.Pointer(&o)))
		t.Log("connect", r, e)
		if e != syscall.Errno(535) { // client was already there
			syscall.WaitForSingleObject(syscall.Handle(ev), 20000)
		}
		return os.NewFile(h, "pipe")
	}
}

func TestDPAPI(t *testing.T) {
	b, err := protect([]byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if c, err := unprotect(b); err != nil || string(c) != "hello" {
		t.Fatal(string(c), err)
	}
}

func TestAutostart(t *testing.T) {
	if autostart() {
		t.Fatal("on")
	}
	if err := setAutostart(true); err != nil || !autostart() {
		t.Fatal(err)
	}
	if err := setAutostart(false); err != nil || autostart() {
		t.Fatal(err)
	}
}

func TestSizes(t *testing.T) {
	if s := unsafe.Sizeof(ifaceData{}); s != 32 {
		t.Fatal(s)
	}
	if s := unsafe.Sizeof(notifyIcon{}); s != 976 {
		t.Fatal(s)
	}
	if s := unsafe.Sizeof(hidCaps{}); s != 64 {
		t.Fatal(s)
	}
	if s := unsafe.Sizeof(wndClass{}); s != 80 {
		t.Fatal(s)
	}
	_, err := openHID(0x03F0, 0x05B7)
	t.Log("hid:", err)
	if err == nil {
		t.Fatal("found a headset?")
	}
}
