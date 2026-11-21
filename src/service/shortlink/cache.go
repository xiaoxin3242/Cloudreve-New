package shortlink

import (
	"sync"
	"time"
)

// The redirect path is anonymous and may be hit thousands of times per minute,
// so a resolved slug is kept in memory for a short while. Every write that can
// change a slug calls InvalidateSlugCache: correctness beats the small win of a
// finer grained invalidation.
const slugCacheTTL = 30 * time.Second

type cachedLookup struct {
	record *redirectRecord
	at     time.Time
}

var (
	slugCacheMu sync.RWMutex
	slugCache   = map[string]cachedLookup{}
)

// cachedRecord returns (record, true) on a hit. A nil record is a cached miss,
// which keeps random slug scans from reaching the database.
func cachedRecord(slug string) (*redirectRecord, bool) {
	slugCacheMu.RLock()
	entry, ok := slugCache[slug]
	slugCacheMu.RUnlock()
	if !ok {
		return nil, false
	}
	if time.Since(entry.at) > slugCacheTTL {
		return nil, false
	}
	if entry.record == nil {
		return nil, true
	}
	copied := *entry.record
	return &copied, true
}

func storeRecord(slug string, record *redirectRecord) {
	slugCacheMu.Lock()
	// Keep the map from growing without bound on a public site: the entries are
	// cheap, but random scans can create millions of keys.
	if len(slugCache) > 20000 {
		slugCache = map[string]cachedLookup{}
	}
	slugCache[slug] = cachedLookup{record: record, at: time.Now()}
	slugCacheMu.Unlock()
}

// InvalidateSlugCache drops every cached lookup. Called on any write.
func InvalidateSlugCache() {
	slugCacheMu.Lock()
	slugCache = map[string]cachedLookup{}
	slugCacheMu.Unlock()
}
