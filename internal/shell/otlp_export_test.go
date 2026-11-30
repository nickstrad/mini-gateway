package shell

func setOTLPSyncSend() func() {
	saved := plantOTLPSyncSend
	plantOTLPSyncSend = true
	return func() { plantOTLPSyncSend = saved }
}
