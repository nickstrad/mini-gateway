package procsrc

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
)

const (
	fdDir         = "/proc/self/fd"
	limitsFile    = "/proc/self/limits"
	openFilesRow  = "Max open files"
	unlimited     = "unlimited"
	fdBatch       = 256
	readerHandles = 1
)

// readFDs reads Linux /proc/self/fd and /proc/self/limits directly rather than
// using build tags; missing files on non-Linux hosts report ok=false cleanly.
func readFDs() (open, limit int64, ok bool) {
	n, err := countFDs()
	if err != nil {
		return 0, 0, false
	}
	l, err := softLimit()
	if err != nil {
		return 0, 0, false
	}
	return n, l, true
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
			// Subtract the directory handle held open by countFDs itself.
			return max(n-readerHandles, 0), nil
		}
		if err != nil {
			return 0, err
		}
	}
}

var errNoLimitRow = errors.New("procsrc: no open-files row")

func softLimit() (int64, error) {
	f, err := os.Open(limitsFile)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		rest, found := strings.CutPrefix(sc.Text(), openFilesRow)
		if !found {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return 0, errNoLimitRow
		}
		if fields[0] == unlimited {
			return clamp(^uint64(0)), nil
		}
		return strconv.ParseInt(fields[0], 10, 64)
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return 0, errNoLimitRow
}
