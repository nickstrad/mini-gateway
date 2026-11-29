//go:build !linux

package procsrc

func readFDs() (open, limit int64, ok bool) { return 0, 0, false }
