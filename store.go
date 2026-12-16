package pipestep

import "sync"

type resultStore struct {
	mu     sync.RWMutex
	values map[TaskKey]any
}

func newResultStore() *resultStore {
	return &resultStore{
		values: make(map[TaskKey]any),
	}
}

func (s *resultStore) Get(key TaskKey) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	val, ok := s.values[key]
	return val, ok
}

func (s *resultStore) Set(result TaskResult) {
	if len(result) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range result {
		s.values[k] = v
	}
}

// Snapshot returns a copy of every value produced so far. The result is safe
// to read while execution continues.
func (s *resultStore) Snapshot() TaskResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(TaskResult, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out
}

func (s *resultStore) HasAll(keys []TaskKey) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, key := range keys {
		if _, ok := s.values[key]; !ok {
			return false
		}
	}
	return true
}
