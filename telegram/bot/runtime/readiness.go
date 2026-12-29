package runtime

import (
	"context"
	"errors"
	"net/http"
	"sync"
)

// Readiness reports whether one runtime is accepting work. The zero value is
// not ready. It is safe to check concurrently, but must not be copied after use.
// It deliberately does not probe Telegram or application dependencies.
type Readiness struct {
	mu      sync.RWMutex
	running bool
	stop    <-chan struct{}
}

// Ready reports local admission readiness, including immediate transition to
// not-ready when the runtime's stop signal is canceled.
func (r *Readiness) Ready() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.running {
		return false
	}
	select {
	case <-r.stop:
		return false
	default:
		return true
	}
}

// ServeHTTP can be mounted on an application-owned readiness endpoint.
func (r *Readiness) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !r.Ready() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (r *Readiness) begin(ctx context.Context) (func(), error) {
	if r == nil {
		return func() {}, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return nil, errors.New("bot runtime: readiness already in use")
	}
	r.running, r.stop = true, ctx.Done()
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.running, r.stop = false, nil
	}, nil
}
