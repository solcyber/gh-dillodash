package ghapi

// size is the entries held and the bytes of their bodies (the tests
// read the cache's bounds through it).
func (c *etagCache) size() (entries, bytes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m), c.bytes
}
