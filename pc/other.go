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
func discordKeys(string)      {}
func discordPickScreen()      {}
func spotifyLoop()            {}
func spotifyCommand(a string) { logf("spotify %s", a) }
func spotifyVolume(set int)   { update(func(s *State) { s.Spotify.Vol = &set }) }
func autostart() bool         { return false }
func setAutostart(bool) error { return nil }
func messageBox(s string)     { println(s) }
func openBrowser(u string)    { println(u) }
func onlyOne() bool           { return true }
func runUI(func())            { select {} }
