package bridge

// beginActivity covers process work outside a model invocation: HTTP commands,
// Flow scans/claims, and execution acceptance. All projects share this runtime.
func (a *agentRuntime) beginActivity() (func(), bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped || a.restarting {
		return nil, false
	}
	a.activities++
	return func() { a.mu.Lock(); a.activities--; a.mu.Unlock() }, true
}

// The idle check and admission fence use the same lock. Busy probes do not
// change owner state or cancel work. Only Maestro subsequently stops/replaces us.
func (a *agentRuntime) prepareRestart() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped || a.activities != 0 || len(a.cancels) != 0 {
		return false
	}
	for _, cancel := range a.dispatches {
		if cancel != nil {
			return false
		}
	}
	a.restarting = true
	return true
}

func (rt *bridgeRuntime) prepareRestart() bool {
	return rt.agents == nil || rt.agents.prepareRestart()
}

func (events *lifecycleEvents) requestRestart() error {
	events.mu.Lock()
	defer events.mu.Unlock()
	if !events.ready || events.stopping || events.prepareRestart == nil || !events.prepareRestart() {
		return nil
	}
	return events.serializer.emit("restart_ready")
}

func restartReadStream(path string) bool {
	return path == "/api/run/logs/stream" || path == "/api/project/changes/stream"
}
