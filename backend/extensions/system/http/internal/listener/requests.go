package listener

import (
	"net/http"
	"sync"
)

type requests struct {
	handler http.Handler
	mu      sync.Mutex
	active  int
	sealed  bool
	done    chan struct{}
}

func (r *requests) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	if r.sealed {
		r.mu.Unlock()
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	r.active++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		if r.sealed && r.active == 0 {
			close(r.done)
		}
		r.mu.Unlock()
	}()
	r.handler.ServeHTTP(w, req)
}

func (r *requests) seal() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sealed = true
	if r.active == 0 {
		close(r.done)
	}
	return r.done
}

func (r *requests) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active
}
