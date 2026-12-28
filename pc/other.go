//go:build !windows

package main

// Test build only: no Windows devices.

import (
	"errors"
	"io"
	"net"
	"os"
)

func protect(b []byte) ([]byte, error)        { return b, nil }
func unprotect(b []byte) ([]byte, error)      { return b, nil }
func openHID(vid, pid uint16) (hidDev, error) { return nil, errors.New("not plugged in") }
func openDiscordPipe() (io.ReadWriteCloser, error) {
	return net.Dial("unix", os.Getenv("PCPANEL_DISCORD"))
}
func discordKeys(string) {}
func discordPickScreen() {}
func callFinder() (func() (string, bool), func()) {
	return func() (string, bool) { return "", false }, func() {}
}
func pressCall(bool) bool     { return false }
func spotifyLoop()            {}
func spotifyCommand(a string) { logf("spotify %s", a) }
func spotifyVolume(set int)   { update(func(s *State) { s.Spotify.Vol = &set }) }
func autostart() bool         { return false }
func setAutostart(bool) error { return nil }
func messageBox(s string)     { println(s) }
func openBrowser(u string)    { println(u) }
func onlyOne() bool           { return true }
func runUI(func())            { select {} }

func startNvidia() (io.ReadWriteCloser, error) { return nil, os.ErrNotExist }
func listen(on func() bool, hit func(string, float32)) error {
	return errors.New("only on Windows")
}
func replayState() (on, known bool) { return false, false }
func clipFolder() string            { return "" }
