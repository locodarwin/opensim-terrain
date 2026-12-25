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
	key string
	m   *terrain.Map
}

const (
	maxCached = 256 << 20 // bytes; four of the largest maps
	cacheTime = 3 * time.Minute
)

func (c *cache) get(key string) *terrain.Map {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.maps {
		if e.key == key {
			c.maps = append(append(c.maps[:i:i], c.maps[i+1:]...), e)
			c.wait()
			return e.m
		}
	}
	return nil
}

func (c *cache) put(key string, m *terrain.Map) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.maps {
		if e.key == key {
			return
		}
	}
	c.maps = append(c.maps, cached{key, m})
	total := 0
	for i := len(c.maps) - 1; i >= 0; i-- {
		if total += 4 * len(c.maps[i].m.Heights); total > maxCached {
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
