package proxy

func (e *Engine) DBInUse() int64 { return e.snap.DBOpen.Value + e.snap.DBConnecting.Value }

func (e *Engine) CancelsOpen() int64 { return e.snap.CancelConns.Value }

func (e *Engine) PoolDials() int64 {
	if e.core == nil {
		return e.snap.DBDials
	}
	return e.core.p.Counts().Dials
}
