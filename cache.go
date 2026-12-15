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

// lruCache is a concurrency-safe, capacity-bounded (and optionally
// weight-bounded) LRU cache.
type lruCache[K comparable, V any] struct {
	mu          sync.Mutex
	capacity    int
	maxWeight   int
	totalWeight int
	items       map[K]*list.Element
	order       *list.List // front = most recently used, back = least recently used
}

type lruEntry[K comparable, V any] struct {
	key    K
	value  V
	weight int
}

func newLRUCache[K comparable, V any](capacity int) *lruCache[K, V] {
	return newWeightedLRUCache[K, V](capacity, 0)
}

func newWeightedLRUCache[K comparable, V any](capacity, maxWeight int) *lruCache[K, V] {
	if capacity <= 0 {
		return nil
	}
	return &lruCache[K, V]{
		capacity:  capacity,
		maxWeight: maxWeight,
		items:     make(map[K]*list.Element, min(capacity, 64)),
		order:     list.New(),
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
	c.setWeighted(key, value, 1)
}

func (c *lruCache[K, V]) setWeighted(key K, value V, weight int) {
	if c == nil {
		return
	}
	if weight < 1 {
		weight = 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maxWeight > 0 && weight > c.maxWeight {
		return
	}
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*lruEntry[K, V])
		c.totalWeight -= ent.weight
		ent.value = value
		ent.weight = weight
		c.totalWeight += weight
		c.order.MoveToFront(el)
	} else {
		el := c.order.PushFront(&lruEntry[K, V]{key: key, value: value, weight: weight})
		c.items[key] = el
		c.totalWeight += weight
	}
	for c.order.Len() > c.capacity || (c.maxWeight > 0 && c.totalWeight > c.maxWeight) {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		ent := oldest.Value.(*lruEntry[K, V])
		c.order.Remove(oldest)
		delete(c.items, ent.key)
		c.totalWeight -= ent.weight
	}
}
