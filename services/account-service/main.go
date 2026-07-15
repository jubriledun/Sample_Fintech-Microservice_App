package main

import (
	"net/http"
	"strings"

	"edgelab/shared"
)

type account struct {
	ID        string `json:"account_id"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Available int64  `json:"available_minor"`
	Ledger    int64  `json:"ledger_minor"`
}

func main() {
	c := shared.NewChaos()
	rdb := shared.NewRedis()
	mux := http.NewServeMux()
	c.Mount(mux)

	seed := []account{
		{"acct_1001", "Ada Lovelace", "NGN", 500000, 500000},
		{"acct_1002", "Grace Hopper", "NGN", 25000000, 25000000},
		{"acct_1003", "Zest Merchant Ltd", "NGN", 1000000000, 1000000000},
	}
	for _, a := range seed {
		shared.SetJSON(rdb, "account:"+a.ID, a, 0)
	}

	// GET /api/v1/accounts
	mux.HandleFunc("/api/v1/accounts", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		out := []account{}
		for _, a := range seed {
			var live account
			if ok, _ := shared.GetJSON(rdb, "account:"+a.ID, &live); ok {
				out = append(out, live)
			}
		}
		shared.WriteJSON(w, 200, shared.J{"data": out, "instance": shared.InstanceID})
	}))

	// GET /api/v1/accounts/{id}  and  /api/v1/accounts/{id}/balance
	mux.HandleFunc("/api/v1/accounts/", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		// parts: api / v1 / accounts / {id} / [balance]
		if len(parts) < 4 {
			shared.Err(w, 404, "not_found")
			return
		}
		id := parts[3]

		var a account
		found, err := shared.GetJSON(rdb, "account:"+id, &a)
		if err != nil {
			shared.Err(w, 503, "store_unavailable")
			return
		}
		if !found {
			shared.Err(w, 404, "account_not_found")
			return
		}

		if len(parts) >= 5 && parts[4] == "balance" {
			shared.WriteJSON(w, 200, shared.J{
				"account_id":      a.ID,
				"currency":        a.Currency,
				"available_minor": a.Available,
				"ledger_minor":    a.Ledger,
				"instance":        shared.InstanceID,
			})
			return
		}
		shared.WriteJSON(w, 200, a)
	}))

	// POST /internal/accounts/debit — called by payment-service, never public
	mux.HandleFunc("/internal/accounts/debit", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			shared.Err(w, 405, "method_not_allowed")
			return
		}
		var req struct {
			AccountID string `json:"account_id"`
			Amount    int64  `json:"amount_minor"`
		}
		if err := shared.Decode(r, &req); err != nil {
			shared.Err(w, 400, "bad_request")
			return
		}
		var a account
		found, _ := shared.GetJSON(rdb, "account:"+req.AccountID, &a)
		if !found {
			shared.Err(w, 404, "account_not_found")
			return
		}
		if a.Available < req.Amount {
			shared.Err(w, 402, "insufficient_funds")
			return
		}
		a.Available -= req.Amount
		a.Ledger -= req.Amount
		shared.SetJSON(rdb, "account:"+a.ID, a, 0)
		shared.WriteJSON(w, 200, shared.J{
			"account_id":      a.ID,
			"available_minor": a.Available,
			"instance":        shared.InstanceID,
		})
	}))

	shared.Serve(mux, "8080")
}