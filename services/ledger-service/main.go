package main

import (
	"fmt"
	"net/http"
	"time"

	"edgelab/shared"

	"github.com/redis/go-redis/v9"
)

type entry struct {
	ID          string `json:"entry_id"`
	PaymentID   string `json:"payment_id"`
	AccountID   string `json:"account_id"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Direction   string `json:"direction"`
	CreatedAt   string `json:"created_at"`
	ServedBy    string `json:"instance"`
}

func main() {
	c := shared.NewChaos()
	rdb := shared.NewRedis()
	mux := http.NewServeMux()
	c.Mount(mux)

	// POST /internal/ledger/entries
	mux.HandleFunc("/internal/ledger/entries", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			shared.Err(w, 405, "method_not_allowed")
			return
		}
		var e entry
		if err := shared.Decode(r, &e); err != nil {
			shared.Err(w, 400, "bad_request")
			return
		}
		e.ID = "ent_" + fmt.Sprint(time.Now().UnixNano())
		e.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		e.ServedBy = shared.InstanceID

		if err := shared.SetJSON(rdb, "entry:"+e.ID, e, 0); err != nil {
			shared.Err(w, 503, "store_unavailable")
			return
		}
		// Index by payment so double-writes are visible in the retry exercise
		rdb.RPush(shared.Ctx, "entries:payment:"+e.PaymentID, e.ID)
		rdb.RPush(shared.Ctx, "entries:all", e.ID)
		rdb.LTrim(shared.Ctx, "entries:all", -500, -1)

		shared.WriteJSON(w, 201, e)
	}))

	// GET /internal/ledger/recent
	mux.HandleFunc("/internal/ledger/recent", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		ids, _ := rdb.LRange(shared.Ctx, "entries:all", -50, -1).Result()
		out := []entry{}
		for _, id := range ids {
			var e entry
			if ok, _ := shared.GetJSON(rdb, "entry:"+id, &e); ok {
				out = append(out, e)
			}
		}
		shared.WriteJSON(w, 200, shared.J{"data": out, "instance": shared.InstanceID})
	}))

	// GET /internal/ledger/payments/{id} — THE DOUBLE-CHARGE DETECTOR.
	// If a proxy retried a POST, entry_count will be > 1.
	mux.HandleFunc("/internal/ledger/payments/", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		pid := r.URL.Path[len("/internal/ledger/payments/"):]
		ids, err := rdb.LRange(shared.Ctx, "entries:payment:"+pid, 0, -1).Result()
		if err != nil && err != redis.Nil {
			shared.Err(w, 503, "store_unavailable")
			return
		}
		shared.WriteJSON(w, 200, shared.J{
			"payment_id":  pid,
			"entry_count": len(ids),
			"entry_ids":   ids,
			"duplicate":   len(ids) > 1,
			"instance":    shared.InstanceID,
		})
	}))

	shared.Serve(mux, "8080")
}