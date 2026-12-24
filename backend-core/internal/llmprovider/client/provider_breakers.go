package client

import (
	"crypto/sha256"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

// providerBreaker gives each provider its own circuit, so one failing provider cannot block others.
type providerBreaker struct {
	breaker *retry.Breaker
	// config fingerprints the base URL and key the circuit protects; another configuration is a new circuit.
	config   [sha256.Size]byte
	active   int
	lastUsed uint64
}

// breakerConfig hashes the URL and key so the cache never keeps the key itself.
func breakerConfig(baseURL, apiKey string) [sha256.Size]byte {
	return sha256.Sum256([]byte(baseURL + "\x00" + apiKey))
}

func (c *HTTPModelCatalog) acquireBreaker(providerID uuid.UUID, config [sha256.Size]byte) (*providerBreaker, error) {
	c.breakerMu.Lock()
	defer c.breakerMu.Unlock()
	if c.breakers == nil {
		c.breakers = make(map[uuid.UUID]*providerBreaker)
	}
	entry, exists := c.breakers[providerID]
	if !exists {
		if len(c.breakers) >= c.MaxBreakers && !c.discardIdleBreaker() {
			return nil, errors.ErrProviderUnavailable
		}
		entry = c.newProviderBreaker(providerID, config)
		c.breakers[providerID] = entry
	}
	if entry.config != config {
		// The operator edited the URL or key: failures of the old target say nothing about the new one. A call still
		// running on the old circuit keeps its own pointer and releases it.
		lastUsed := entry.lastUsed
		entry = c.newProviderBreaker(providerID, config)
		entry.lastUsed = lastUsed
		c.breakers[providerID] = entry
	}
	c.breakerClock++
	entry.lastUsed = c.breakerClock
	entry.active++
	return entry, nil
}

func (c *HTTPModelCatalog) newProviderBreaker(providerID uuid.UUID, config [sha256.Size]byte) *providerBreaker {
	return &providerBreaker{breaker: c.Breaker.ForProvider("provider-" + providerID.String()), config: config}
}

func (c *HTTPModelCatalog) releaseBreaker(entry *providerBreaker) {
	c.breakerMu.Lock()
	defer c.breakerMu.Unlock()
	entry.active--
}

func (c *HTTPModelCatalog) discardIdleBreaker() bool {
	var oldest *providerBreaker
	var oldestID uuid.UUID
	for id, entry := range c.breakers {
		// Resetting a failing or in-flight circuit would bypass provider protection.
		if entry.active == 0 && entry.breaker.CanDiscard() && (oldest == nil || entry.lastUsed < oldest.lastUsed) {
			oldest, oldestID = entry, id
		}
	}
	if oldest == nil {
		return false
	}
	delete(c.breakers, oldestID)
	return true
}
