package agent

type Subscriber chan Snapshot

func (a *Agent) Subscribe() (Subscriber, func()) {
	ch := make(Subscriber, 8)

	a.subsMu.Lock()
	if a.subs == nil {
		a.subs = make(map[Subscriber]struct{})
	}
	a.subs[ch] = struct{}{}
	a.subsMu.Unlock()

	ch <- a.State()

	return ch, func() {
		a.subsMu.Lock()
		if _, ok := a.subs[ch]; ok {
			delete(a.subs, ch)
			close(ch)
		}
		a.subsMu.Unlock()
	}
}

func (a *Agent) broadcast(snap Snapshot) {
	a.subsMu.RLock()
	defer a.subsMu.RUnlock()

	for ch := range a.subs {
		select {
		case ch <- snap:
		default:
		}
	}
}
