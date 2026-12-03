package interceptor

// PendingHashes reports body hashes recorded by codecs but not yet taken.
func PendingHashes() int64 { return pending.Load() }
