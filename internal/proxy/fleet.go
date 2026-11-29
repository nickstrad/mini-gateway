package proxy

// DBInUse returns the number of database connections currently open or connecting.
func (e *Engine) DBInUse() int64 { return e.snap.DBOpen.Value + e.snap.DBConnecting.Value }

// CancelsOpen returns the number of out-of-band cancel connections currently open.
func (e *Engine) CancelsOpen() int64 { return e.snap.CancelConns.Value }

// PoolDials returns the cumulative count of database dial attempts made by the engine.
func (e *Engine) PoolDials() int64 {
	if e.core == nil {
		return e.snap.DBDials
	}
	return e.core.p.Counts().Dials
}
