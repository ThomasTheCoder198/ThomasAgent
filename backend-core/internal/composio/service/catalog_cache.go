package service

import (
	"sync"
	"time"
)

// catalogCache keeps Composio's toolkit catalog answers in process. The catalog is the same for every org (one
// platform key), so one entry serves all of them; org state is never put in here. Concurrent misses for one key share
// a single upstream call (single-flight), so a cold cache does not fan out one request per viewer.
type catalogCache[V any] struct {
	ttl     time.Duration
	max     int
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]cacheEntry[V]
	flights map[string]*flight[V]
}

type cacheEntry[V any] struct {
	value   V
	expires time.Time
}

type flight[V any] struct {
	done  chan struct{}
	value V
	err   error
}

func newCatalogCache[V any](ttl time.Duration, max int, now func() time.Time) *catalogCache[V] {
	return &catalogCache[V]{ttl: ttl, max: max, now: now, entries: map[string]cacheEntry[V]{}, flights: map[string]*flight[V]{}}
}

// get returns the cached value for key, or runs load once for all concurrent callers. A failed load is not cached.
func (c *catalogCache[V]) get(key string, load func() (V, error)) (V, error) {
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && c.now().Before(entry.expires) {
		c.mu.Unlock()
		return entry.value, nil
	}
	if running, ok := c.flights[key]; ok {
		c.mu.Unlock()
		<-running.done
		return running.value, running.err
	}
	running := &flight[V]{done: make(chan struct{})}
	c.flights[key] = running
	c.mu.Unlock()

	running.value, running.err = load()

	c.mu.Lock()
	delete(c.flights, key)
	if running.err == nil {
		c.store(key, running.value)
	}
	c.mu.Unlock()
	close(running.done)
	return running.value, running.err
}

// store adds an entry, first making room: expired entries go, then (still full) the one expiring soonest.
func (c *catalogCache[V]) store(key string, value V) {
	if _, exists := c.entries[key]; !exists {
		c.makeRoom()
	}
	c.entries[key] = cacheEntry[V]{value: value, expires: c.now().Add(c.ttl)}
}

// makeRoom frees one slot when the cache is full: expired entries go first, then the one expiring soonest.
func (c *catalogCache[V]) makeRoom() {
	if len(c.entries) < c.max {
		return
	}
	now := c.now()
	var oldestKey string
	var oldest time.Time
	for k, entry := range c.entries {
		if !now.Before(entry.expires) {
			delete(c.entries, k)
			continue
		}
		if oldestKey == "" || entry.expires.Before(oldest) {
			oldestKey, oldest = k, entry.expires
		}
	}
	if len(c.entries) >= c.max {
		delete(c.entries, oldestKey)
	}
}
