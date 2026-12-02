package app

// The song pauses when the output device changes, but only when the listener
// asked for that in Settings.

import (
	"testing"

	"github.com/egoist/mygo/audio"

	"mygo-music/internal/music"
)

func TestDeviceChangedPauses(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船")})
	a.pl.Attach(audio.NewPlayer(&silence{}))
	a.settings.AutoPause = true
	a.deviceChanged()
	if a.pl.Playing() {
		t.Error("song still playing after the device changed")
	}
	// Off, the song plays on at the new device.
	a.pl.Attach(audio.NewPlayer(&silence{}))
	a.settings.AutoPause = false
	a.deviceChanged()
	if !a.pl.Playing() {
		t.Error("song paused although the setting is off")
	}
	// Paused already, a device changed doesn't start it again.
	a.settings.AutoPause = true
	a.deviceChanged()
	if a.pl.Playing() {
		t.Error("song started although it was paused")
	}
}
