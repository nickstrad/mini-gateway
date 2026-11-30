package otlp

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
	case "fold-at-push":
		plant.foldAtPush = true
	case "bucket-shift":
		plant.bucketShift = true
	default:
		panic("unknown plant " + name)
	}
	return func() { plant = saved }
}

func SetPayloadCap(n int64) func() {
	saved := payloadCap
	payloadCap = n
	return func() { payloadCap = saved }
}
