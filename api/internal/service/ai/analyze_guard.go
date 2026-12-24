package ai

import (
	"sync"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

const (
	analyzeCacheTTL    = 10 * time.Minute
	analyzeCacheSize   = 500
	analyzeLimitWindow = 10 * time.Minute
	analyzeLimitCount  = 20 // follow-up questions count too
	preparedTTL        = 30 * time.Minute
	preparedSize       = 100
)

type analyzeCacheEntry struct {
	value   view.RespAIAnalyze
	expires time.Time
}

// AnalyzeGuard reuses recent results and limits how often a user can call the model.
// It lives in memory, so every replica counts on its own.
type AnalyzeGuard struct {
	mu    sync.Mutex
	now   func() time.Time
	cache map[string]analyzeCacheEntry
	calls map[int][]time.Time

	prepared map[string]preparedEntry
}

type preparedEntry struct {
	value   *Prepared
	expires time.Time
}

// GetPrepared returns the input of an earlier analysis, so that a question does not collect it again
func (g *AnalyzeGuard) GetPrepared(key string) *Prepared {
	g.mu.Lock()
	defer g.mu.Unlock()
	if entry, ok := g.prepared[key]; ok && g.now().Before(entry.expires) {
		return entry.value
	}
	return nil
}

func (g *AnalyzeGuard) PutPrepared(key string, value *Prepared) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for k, entry := range g.prepared {
		if !now.Before(entry.expires) || len(g.prepared) >= preparedSize {
			delete(g.prepared, k)
		}
	}
	g.prepared[key] = preparedEntry{value: value, expires: now.Add(preparedTTL)}
}

func NewAnalyzeGuard() *AnalyzeGuard {
	return &AnalyzeGuard{now: time.Now, cache: map[string]analyzeCacheEntry{}, calls: map[int][]time.Time{}, prepared: map[string]preparedEntry{}}
}

func (g *AnalyzeGuard) Get(key string) (view.RespAIAnalyze, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.cache[key]
	if !ok || !g.now().Before(entry.expires) {
		return view.RespAIAnalyze{}, false
	}
	return entry.value, true
}

func (g *AnalyzeGuard) Put(key string, value view.RespAIAnalyze) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for k, entry := range g.cache {
		if !now.Before(entry.expires) || len(g.cache) >= analyzeCacheSize {
			delete(g.cache, k)
		}
	}
	g.cache[key] = analyzeCacheEntry{value: value, expires: now.Add(analyzeCacheTTL)}
}

// Allow counts one call of the user and reports whether it is within the limit
func (g *AnalyzeGuard) Allow(uid int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	recent := make([]time.Time, 0, analyzeLimitCount)
	for _, t := range g.calls[uid] {
		if now.Sub(t) < analyzeLimitWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) >= analyzeLimitCount {
		g.calls[uid] = recent
		return false
	}
	g.calls[uid] = append(recent, now)
	return true
}
