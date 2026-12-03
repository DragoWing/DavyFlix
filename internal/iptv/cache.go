package iptv

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Cache holds built lineups and guides so every page view does not hit the
// provider. Redis shares them across API nodes; without Redis an in-process
// cache is used.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
}

// NewCache returns a Redis cache, or an in-memory one when client is nil.
func NewCache(client *redis.Client) Cache {
	if client == nil {
		return &memoryCache{entries: map[string]memoryEntry{}}
	}
	return redisCache{client: client}
}

type redisCache struct{ client *redis.Client }

func (c redisCache) Get(ctx context.Context, key string) ([]byte, bool) {
	b, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, false
	}
	return b, true
}

func (c redisCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) {
	_ = c.client.Set(ctx, key, value, ttl).Err()
}

type memoryEntry struct {
	value   []byte
	expires time.Time
}

// memoryCache is a bounded TTL map for single-node deployments without Redis.
type memoryCache struct {
	mu      sync.Mutex
	entries map[string]memoryEntry
}

const memoryCacheMaxEntries = 256

func (c *memoryCache) Get(_ context.Context, key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expires) {
		delete(c.entries, key)
		return nil, false
	}
	return e.value, true
}

func (c *memoryCache) Set(_ context.Context, key string, value []byte, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if len(c.entries) >= memoryCacheMaxEntries {
		for k, e := range c.entries {
			if now.After(e.expires) {
				delete(c.entries, k)
			}
		}
		for k := range c.entries {
			if len(c.entries) < memoryCacheMaxEntries {
				break
			}
			delete(c.entries, k)
		}
	}
	c.entries[key] = memoryEntry{value: value, expires: now.Add(ttl)}
}

// cacheKey scopes an entry to one profile and one version of its source.
func cacheKey(kind string, o Owner, src *Source) string {
	return "davyflix:iptv:" + kind + ":" + strconv.Itoa(o.UserID) + ":" + o.ProfileID + ":" + src.fingerprint()
}

// encodeCached gzips the JSON form of v; lineups and guides compress ~10x.
func encodeCached(v any) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := json.NewEncoder(gz).Encode(v); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeCached(b []byte, v any) error {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	return json.NewDecoder(io.LimitReader(gz, 512<<20)).Decode(v)
}

// stamped is a cached value with the time it was built, so a reader can tell
// a fresh entry from one to rebuild in the background.
type stamped[T any] struct {
	Value   T     `json:"v"`
	BuiltAt int64 `json:"b"` // Unix seconds
}

func (st *stamped[T]) stale(now time.Time, fresh time.Duration) bool {
	return now.Sub(time.Unix(st.BuiltAt, 0)) >= fresh
}

// memo keeps the decoded form of the most recently used lineups and guides on
// this node, so a page view does not unzip and decode a large guide again.
// The shared Cache stays the source of truth across nodes.
type memo struct {
	mu      sync.Mutex
	entries map[string]any
	order   []string
}

const memoMaxEntries = 16

func newMemo() *memo { return &memo{entries: map[string]any{}} }

func (m *memo) get(key string) (any, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.entries[key]
	return v, ok
}

func (m *memo) put(key string, v any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.entries[key]; !ok {
		m.order = append(m.order, key)
	}
	m.entries[key] = v
	for len(m.order) > memoMaxEntries {
		delete(m.entries, m.order[0])
		m.order = m.order[1:]
	}
}

// cacheBuild builds a value for loadCached. good reports a result worth
// replacing an older one with: a guide that came back empty is not, so a
// provider hiccup never wipes a working guide.
type cacheBuild[T any] func(ctx context.Context) (value T, good bool, err error)

// loadCached returns the value under key without making the viewer wait
// whenever the server has any copy: from this node's memo, then from the
// shared cache. A copy older than fresh is still returned at once and rebuilt
// in the background (stale-while-revalidate). Only a cold key is built while
// the request waits, and concurrent requests share that one build.
func loadCached[T any](s *Service, ctx context.Context, key string, fresh time.Duration, build cacheBuild[T]) (T, error) {
	now := s.now()
	if v, ok := s.memo.get(key); ok {
		if st, typed := v.(*stamped[T]); typed {
			if st.stale(now, fresh) {
				refreshCached(s, key, fresh, build, st)
			}
			return st.Value, nil
		}
	}
	if b, ok := s.cache.Get(ctx, key); ok {
		var st stamped[T]
		if decodeCached(b, &st) == nil && st.BuiltAt != 0 {
			s.memo.put(key, &st)
			if st.stale(now, fresh) {
				refreshCached(s, key, fresh, build, &st)
			}
			return st.Value, nil
		}
	}
	v, err, _ := s.builds.Do(key, func() (any, error) {
		// Detached from the request so a client that navigates away does
		// not waste a build another request is waiting on.
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildTimeout)
		defer cancel()
		return rebuildCached(s, bctx, key, fresh, build, nil)
	})
	st, typed := v.(*stamped[T])
	if err != nil || !typed {
		var zero T
		return zero, err
	}
	return st.Value, nil
}

// refreshCached rebuilds a stale entry in the background, once per key at a
// time. Another API node may have refreshed the shared cache already; then
// its copy is taken instead of asking the provider again.
func refreshCached[T any](s *Service, key string, fresh time.Duration, build cacheBuild[T], prev *stamped[T]) {
	if _, busy := s.refreshing.LoadOrStore(key, struct{}{}); busy {
		return
	}
	go func() {
		defer s.refreshing.Delete(key)
		_, _, _ = s.builds.Do(key, func() (any, error) {
			ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
			defer cancel()
			if b, ok := s.cache.Get(ctx, key); ok {
				var st stamped[T]
				if decodeCached(b, &st) == nil && st.BuiltAt > prev.BuiltAt && !st.stale(s.now(), fresh) {
					s.memo.put(key, &st)
					return &st, nil
				}
			}
			return rebuildCached(s, ctx, key, fresh, build, prev)
		})
	}()
}

// rebuildCached builds a value and stores it in the memo and the shared
// cache. When the build fails or is not good and an older copy exists, the
// older copy is kept and tried again after staleRetry.
func rebuildCached[T any](s *Service, ctx context.Context, key string, fresh time.Duration, build cacheBuild[T], prev *stamped[T]) (*stamped[T], error) {
	now := s.now()
	retryAt := now.Add(staleRetry - fresh).Unix()
	value, good, err := build(ctx)
	var st *stamped[T]
	switch {
	case (err != nil || !good) && prev != nil:
		st = &stamped[T]{Value: prev.Value, BuiltAt: retryAt}
	case err != nil:
		return nil, err
	case !good:
		st = &stamped[T]{Value: value, BuiltAt: retryAt}
	default:
		st = &stamped[T]{Value: value, BuiltAt: now.Unix()}
	}
	s.memo.put(key, st)
	if b, err := encodeCached(st); err == nil {
		s.cache.Set(ctx, key, b, keepTTL)
	}
	return st, nil
}
