package procsrc

import (
	"errors"
	"io"
	"os"
	"syscall"
)

const (
	fdDir         = "/proc/self/fd"
	fdBatch       = 256
	readerHandles = 1
)

func readFDs() (open, limit int64, ok bool) {
	n, err := countFDs()
	if err != nil {
		return 0, 0, false
	}
	var rl syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rl); err != nil {
		return 0, 0, false
	}
	return n, clamp(rl.Cur), true
}

func countFDs() (int64, error) {
	d, err := os.Open(fdDir)
	if err != nil {
		return 0, err
	}
	defer d.Close()
	var n int64
	for {
		names, err := d.Readdirnames(fdBatch)
		n += int64(len(names))
		if errors.Is(err, io.EOF) {
			return max(n-readerHandles, 0), nil
		}
		if err != nil {
			return 0, err
		}
	}
}
