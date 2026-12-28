package main

import (
	_ "embed"
	"os"
	"strings"
)

func spotifyFrom(title string, old SpotifyState) SpotifyState {
	if title == "" {
		return SpotifyState{}
	}
	if a, t, ok := strings.Cut(title, " - "); ok {
		return SpotifyState{Open: true, Playing: true, Title: t, Artist: a, Vol: old.Vol}
	}
	old.Open, old.Playing = true, false
	return old
}

//go:embed tray.png
var trayPNG []byte

// iconPNG is the Pawnel cat for the tray.
func iconPNG() []byte { return trayPNG }

func main() {
	if !onlyOne() {
		messageBox("Pawnel is already running. Click its cat icon next to the clock.")
		return
	}
	loadConfig()
	update(func(s *State) { s.PC = pcName() })
	if err := serve(); err != nil {
		messageBox("Pawnel could not start: " + err.Error())
		return
	}
	url, err := serveSetup()
	if err != nil {
		messageBox("The setup page could not start: " + err.Error())
		return
	}
	go discordLoop()
	go spotifyLoop()
	go batteryLoop()
	go clipLoop()
	go jarvisLoop()
	open := func() { openBrowser(url()) }
	if len(os.Args) < 2 || os.Args[1] != "-quiet" {
		open()
	}
	runUI(open)
}
