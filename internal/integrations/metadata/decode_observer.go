package metadata

import "sync"

// decodeObservers are the callbacks ObserveDecodes registered. Production
// registers none.
var decodeObservers struct {
	sync.Mutex
	next int
	byID map[int]func(path string)
}

// ObserveDecodes calls observe with the Registry path on every content decode a
// Store read in this process runs, until the returned function is called. It is
// the seam tests count decodes through; observe must not read a Registry.
func ObserveDecodes(observe func(path string)) (stop func()) {
	decodeObservers.Lock()
	defer decodeObservers.Unlock()
	if decodeObservers.byID == nil {
		decodeObservers.byID = make(map[int]func(path string))
	}
	id := decodeObservers.next
	decodeObservers.next++
	decodeObservers.byID[id] = observe
	return func() {
		decodeObservers.Lock()
		defer decodeObservers.Unlock()
		delete(decodeObservers.byID, id)
	}
}

func observeDecode(path string) {
	decodeObservers.Lock()
	defer decodeObservers.Unlock()
	for _, observe := range decodeObservers.byID {
		observe(path)
	}
}
