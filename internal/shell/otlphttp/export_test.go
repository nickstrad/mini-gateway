package otlphttp

func setPlant(name string) func() {
	saved := plant
	switch name {
	case "sync-send":
		plant.syncSend = true
	case "whole-body":
		plant.wholeBody = true
	case "connect-only":
		plant.connectOnly = true
	case "ignore-stop":
		plant.ignoreStop = true
	case "keep-running":
		plant.keepRunning = true
	case "no-backstop":
		plant.connectOnly = true
		plant.noBackstop = true
	default:
		panic("unknown plant " + name)
	}
	return func() { plant = saved }
}

// SetPlant enables a named fault injection switch for runner tests and returns
// a restore function.
func SetPlant(name string) func() { return setPlant(name) }
