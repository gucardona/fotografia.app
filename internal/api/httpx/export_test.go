package httpx

// Keys is how many addresses the limiter remembers.
func (l *RateLimiter) Keys() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.hits) }
