package shared

import (
	"fmt"
	"math/rand"
	"net/http"
	"sync/atomic"
	"time"
)

type Chaos struct {
	healthy   atomic.Bool
	latencyMs atomic.Int64
	errorPct  atomic.Int64
	inFlight  atomic.Int64
	total     atomic.Int64
}

func NewChaos() *Chaos {
	c := &Chaos{}
	c.healthy.Store(true)
	return c
}

// Wrap injects the currently configured latency and error rate.
func (c *Chaos) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c.inFlight.Add(1)
		c.total.Add(1)
		defer c.inFlight.Add(-1)

		if d := c.latencyMs.Load(); d > 0 {
			select {
			case <-time.After(time.Duration(d) * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
		if p := c.errorPct.Load(); p > 0 && rand.Int63n(100) < p {
			Err(w, 500, "injected_failure")
			return
		}
		next(w, r)
	}
}

// Mount adds /healthz and the /chaos/* control plane.
func (c *Chaos) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if !c.healthy.Load() {
			WriteJSON(w, 503, J{"status": "unhealthy", "instance": InstanceID})
			return
		}
		WriteJSON(w, 200, J{
			"status":   "ok",
			"service":  ServiceName,
			"instance": InstanceID,
			"version":  Version,
		})
	})

	mux.HandleFunc("/chaos/health", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("v") == "up"
		c.healthy.Store(v)
		WriteJSON(w, 200, J{"healthy": v, "instance": InstanceID})
	})

	mux.HandleFunc("/chaos/latency", func(w http.ResponseWriter, r *http.Request) {
		var ms int64
		fmt.Sscanf(r.URL.Query().Get("ms"), "%d", &ms)
		c.latencyMs.Store(ms)
		WriteJSON(w, 200, J{"latency_ms": ms, "instance": InstanceID})
	})

	mux.HandleFunc("/chaos/errors", func(w http.ResponseWriter, r *http.Request) {
		var p int64
		fmt.Sscanf(r.URL.Query().Get("pct"), "%d", &p)
		c.errorPct.Store(p)
		WriteJSON(w, 200, J{"error_pct": p, "instance": InstanceID})
	})

	mux.HandleFunc("/chaos/status", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, J{
			"instance":   InstanceID,
			"service":    ServiceName,
			"healthy":    c.healthy.Load(),
			"latency_ms": c.latencyMs.Load(),
			"error_pct":  c.errorPct.Load(),
			"in_flight":  c.inFlight.Load(),
			"total":      c.total.Load(),
		})
	})
}