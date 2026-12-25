package tidal

// RateLimitError carries only a sanitized retry delay.
type RateLimitError string

func (e RateLimitError) Error() string { return string(e) }
