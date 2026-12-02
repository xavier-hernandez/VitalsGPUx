//go:build !linux

package main

// xeVRAM is only available on Linux, where the xe driver lives.
func xeVRAM(string) (total, used uint64, ok bool) { return 0, 0, false }
