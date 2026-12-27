//go:build !darwin || !cgo

package main

// trayTwoLines: only the macOS menu bar shows the speed beside the icon
// (see trayspeed_darwin.go).
func trayTwoLines([2]string) bool { return true }
