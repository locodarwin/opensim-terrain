package store

import (
	"sync"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// cache keeps the last few maps that were worked out, so dragging a road about
// doesn't start from the files each time. Maps in it are not to be altered.
type cache struct {
	mu    sync.Mutex
	maps  []cached // most recently used last
	timer *time.Timer
}

type cached struct {
	key  string
	v    any
	size int // bytes
}

const (
	maxCached = 256 << 20 // bytes; four of the largest maps
	cacheTime = 3 * time.Minute
)

func (c *cache) get(key string) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.maps {
		if e.key == key {
			c.maps = append(append(c.maps[:i:i], c.maps[i+1:]...), e)
			c.wait()
			return e.v
		}
	}
	return nil
}

// terrain gets a map that was put in, nil if it is gone.
func (c *cache) terrain(key string) *terrain.Map {
	m, _ := c.get(key).(*terrain.Map)
	return m
}

func (c *cache) put(key string, v any, size int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.maps {
		if e.key == key {
			return
		}
	}
	c.maps = append(c.maps, cached{key, v, size})
	total := 0
	for i := len(c.maps) - 1; i >= 0; i-- {
		if total += c.maps[i].size; total > maxCached {
			c.maps = append([]cached(nil), c.maps[i+1:]...)
			break
		}
	}
	c.wait()
}

// wait lets go of everything once nobody has needed it for a while.
func (c *cache) wait() {
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(cacheTime, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.maps = nil
	})
}
