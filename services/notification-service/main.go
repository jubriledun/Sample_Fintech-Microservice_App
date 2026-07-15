package main

import (
	"fmt"
	"math/rand"
	"net/http"
	"time"

	"edgelab/shared"
)

type notification struct {
	ID        string `json:"notification_id"`
	Event     string `json:"event"`
	PaymentID string `json:"payment_id"`
	AccountID string `json:"account_id"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	ServedBy  string `json:"instance"`
}

func main() {
	c := shared.NewChaos()
	rdb := shared.NewRedis()
	mux := http.NewServeMux()
	c.Mount(mux)

	// Baseline slowness, on top of any injected chaos.
	// Simulates calling a real webhook endpoint over the internet.
	baseMin := shared.EnvInt("WEBHOOK_MIN_MS", 80)
	baseMax := shared.EnvInt("WEBHOOK_MAX_MS", 250)

	mux.HandleFunc("/internal/notify", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			shared.Err(w, 405, "method_not_allowed")
			return
		}
		var n notification
		if err := shared.Decode(r, &n); err != nil {
			shared.Err(w, 400, "bad_request")
			return
		}

		// The "webhook call" — this is the coupling
		delay := baseMin
		if baseMax > baseMin {
			delay += rand.Intn(baseMax - baseMin)
		}
		select {
		case <-time.After(time.Duration(delay) * time.Millisecond):
		case <-r.Context().Done():
			return
		}

		n.ID = "ntf_" + fmt.Sprint(time.Now().UnixNano())
		n.Status = "delivered"
		n.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		n.ServedBy = shared.InstanceID

		shared.SetJSON(rdb, "notification:"+n.ID, n, 24*time.Hour)
		rdb.RPush(shared.Ctx, "notifications:all", n.ID)
		rdb.LTrim(shared.Ctx, "notifications:all", -200, -1)

		shared.WriteJSON(w, 202, n)
	}))

	// GET /internal/notify/recent
	mux.HandleFunc("/internal/notify/recent", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		ids, _ := rdb.LRange(shared.Ctx, "notifications:all", -50, -1).Result()
		out := []notification{}
		for _, id := range ids {
			var n notification
			if ok, _ := shared.GetJSON(rdb, "notification:"+id, &n); ok {
				out = append(out, n)
			}
		}
		shared.WriteJSON(w, 200, shared.J{"data": out, "instance": shared.InstanceID})
	}))

	shared.Serve(mux, "8080")
}