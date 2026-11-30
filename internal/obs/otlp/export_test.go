package otlp

// SetPlant enables a named fault injection switch for tests and returns a
// restore function.
func SetPlant(name string) func() {
	saved := plant
	switch name {
	case "unbounded-queue":
		plant.unboundedQueue = true
	case "no-budget":
		plant.noBudget = true
	case "no-jitter":
		plant.noJitter = true
	case "retry-all":
		plant.retryAll = true
	case "requeue-last":
		plant.requeueLast = true
		plant.staleSend = true
	case "fold-at-push":
		plant.foldAtPush = true
	case "bucket-shift":
		plant.bucketShift = true
	case "no-byte-cap":
		plant.noByteCap = true
	case "stale-send":
		plant.staleSend = true
	default:
		panic("unknown plant " + name)
	}
	return func() { plant = saved }
}

// SetPayloadCap overrides the single-payload byte limit for tests and returns a
// restore function.
func SetPayloadCap(n int64) func() {
	saved := payloadCap
	payloadCap = n
	return func() { payloadCap = saved }
}

// SetQueueBytesCap overrides the total queued encoded byte limit for tests and
// returns a restore function.
func SetQueueBytesCap(n int64) func() {
	saved := queueCap
	queueCap = n
	return func() { queueCap = saved }
}
