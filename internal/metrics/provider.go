package metrics

import (
	"sync"
	"time"

	"github.com/Sifr-Dev/Gravity/api/v1alpha1"
)

// Provider creates Sources for the endpoint configured on a GravityApp. Each
// app may point at a different Prometheus, so the reconciler resolves a
// Source per release instead of sharing a single client.
type Provider interface {
	Source(endpoint string, queries v1alpha1.QueryTemplates) Source
}

// CachedProvider memoises Prometheus clients by endpoint and query set.
type CachedProvider struct {
	Timeout time.Duration

	mu      sync.Mutex
	sources map[string]Source
}

// NewCachedProvider returns a Provider with a 10s query timeout.
func NewCachedProvider() *CachedProvider {
	return &CachedProvider{
		Timeout: 10 * time.Second,
		sources: map[string]Source{},
	}
}

// Source implements Provider.
func (p *CachedProvider) Source(endpoint string, queries v1alpha1.QueryTemplates) Source {
	key := endpoint + "|" + queries.ErrorRate + "|" + queries.LatencyP99 + "|" + queries.Requests

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sources == nil {
		p.sources = map[string]Source{}
	}
	if src, ok := p.sources[key]; ok {
		return src
	}
	src := NewPrometheus(endpoint, queries, p.Timeout)
	p.sources[key] = src
	return src
}
