package app

import (
	"sync"
	"time"
)

type Cache struct {
	ttl   time.Duration
	mu    sync.RWMutex
	items map[string]cacheItem
}

type cacheItem struct {
	value     any
	expiresAt time.Time
}

func NewCache(ttl time.Duration) *Cache {
	return &Cache{
		ttl:   ttl,
		items: make(map[string]cacheItem),
	}
}

func (c *Cache) Get(key string) (any, bool) {
	now := time.Now()

	c.mu.RLock()
	item, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if now.Before(item.expiresAt) {
		return item.value, true
	}

	c.mu.Lock()
	if current, ok := c.items[key]; ok && !now.Before(current.expiresAt) {
		delete(c.items, key)
	}
	c.mu.Unlock()
	return nil, false
}

func (c *Cache) Set(key string, value any) {
	c.mu.Lock()
	c.items[key] = cacheItem{
		value:     value,
		expiresAt: time.Now().Add(c.ttl),
	}
	c.mu.Unlock()
}
