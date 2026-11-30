package procsrc

func NewWithLevels(read func() Levels) *Reader { return newReader(read) }

func FreezeGoroutines(r *Reader) { r.freezeGoroutines = true }
