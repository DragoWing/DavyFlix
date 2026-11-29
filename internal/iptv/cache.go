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
