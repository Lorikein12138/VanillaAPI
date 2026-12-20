//go:build embed

package web

import "sync"

// HTMLCache stores the shared settings-injected template. Route metadata and
// request nonces are rendered after the lookup.
type HTMLCache struct {
	mu              sync.RWMutex
	cached          *CachedHTML
	settingsVersion uint64
}

type CachedHTML struct {
	Content        []byte
	SEO            seoConfig
	SettingsLoaded bool
}

func NewHTMLCache() *HTMLCache {
	return &HTMLCache{}
}

func (c *HTMLCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settingsVersion++
	c.cached = nil
}

func (c *HTMLCache) Get() (*CachedHTML, uint64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cached, c.settingsVersion
}

// Set rejects a refresh that started before the last settings invalidation.
func (c *HTMLCache) Set(entry *CachedHTML, version uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if version != c.settingsVersion {
		return false
	}
	c.cached = entry
	return true
}
