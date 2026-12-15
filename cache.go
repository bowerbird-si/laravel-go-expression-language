package expressionlanguage

import (
	"container/list"
	"sync"
)

// Cache stores parsed expressions externally across evaluations.
// Implementations must be safe for concurrent use if the [*ExpressionLanguage]
// is shared across goroutines.
//
// PHP equivalent: Psr\Cache\CacheItemPoolInterface parameter to ExpressionLanguage::__construct().
type Cache interface {
	// Get retrieves a cached [*ParsedExpression] by its canonical cache key.
	Get(key string) (*ParsedExpression, bool)
	// Set stores expr under key.
	Set(key string, expr *ParsedExpression)
}

// lruCache is a concurrency-safe, capacity-bounded LRU cache.
type lruCache[K comparable, V any] struct {
	mu       sync.Mutex
	capacity int
	items    map[K]*list.Element
	order    *list.List // front = most recently used, back = least recently used
}

type lruEntry[K comparable, V any] struct {
	key   K
	value V
}

func newLRUCache[K comparable, V any](capacity int) *lruCache[K, V] {
	if capacity <= 0 {
		return nil
	}
	return &lruCache[K, V]{
		capacity: capacity,
		items:    make(map[K]*list.Element, min(capacity, 64)),
		order:    list.New(),
	}
}

func (c *lruCache[K, V]) get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return zero, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*lruEntry[K, V]).value, true
}

func (c *lruCache[K, V]) set(key K, value V) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		el.Value.(*lruEntry[K, V]).value = value
		c.order.MoveToFront(el)
		return
	}
	if c.order.Len() >= c.capacity {
		oldest := c.order.Back()
		if oldest != nil {
			c.order.Remove(oldest)
			delete(c.items, oldest.Value.(*lruEntry[K, V]).key)
		}
	}
	el := c.order.PushFront(&lruEntry[K, V]{key: key, value: value})
	c.items[key] = el
}
