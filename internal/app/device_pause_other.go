//go:build !windows

package app

// watchDevices is nothing off Windows, where the audio device API tells of
// the default output going or changing.
func (a *app) watchDevices() {}
