package app

import "sync"

type SingleFlight struct {
	mu    sync.Mutex
	calls map[string]*call
}

type call struct {
	wg    sync.WaitGroup
	value any
	err   error
}

func NewSingleFlight() *SingleFlight {
	return &SingleFlight{calls: make(map[string]*call)}
}

func (g *SingleFlight) Do(key string, fn func() (any, error)) (any, error) {
	g.mu.Lock()
	if existing, ok := g.calls[key]; ok {
		g.mu.Unlock()
		existing.wg.Wait()
		return existing.value, existing.err
	}

	current := &call{}
	current.wg.Add(1)
	g.calls[key] = current
	g.mu.Unlock()

	current.value, current.err = fn()
	current.wg.Done()

	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()

	return current.value, current.err
}
