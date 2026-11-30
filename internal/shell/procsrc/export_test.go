package procsrc

// NewWithLevels constructs a Reader backed by a scripted level function for tests.
func NewWithLevels(read func() Levels) *Reader { return newReader(read) }

// FreezeGoroutines latches r's goroutine reading at its first observed value for canary tests.
func FreezeGoroutines(r *Reader) { r.freezeGoroutines = true }
