package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"edgelab/shared"
)

var client = &http.Client{Timeout: 30 * time.Second}

type payment struct {
	ID             string `json:"payment_id"`
	AccountID      string `json:"account_id"`
	AmountMinor    int64  `json:"amount_minor"`
	Currency       string `json:"currency"`
	Status         string `json:"status"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	CreatedAt      string `json:"created_at"`
	ServedBy       string `json:"instance"`
}

func main() {
	c := shared.NewChaos()
	rdb := shared.NewRedis()
	mux := http.NewServeMux()
	c.Mount(mux)

	accountURL := shared.Env("ACCOUNT_URL", "http://account-service:8080")
	ledgerURL := shared.Env("LEDGER_URL", "http://ledger-service:8080")
	notifyURL := shared.Env("NOTIFY_URL", "http://notification-service:8080")

	mux.HandleFunc("/api/v1/payments", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			shared.Err(w, 405, "method_not_allowed")
			return
		}

		var req struct {
			AccountID   string `json:"account_id"`
			AmountMinor int64  `json:"amount_minor"`
			Currency    string `json:"currency"`
		}
		if err := shared.Decode(r, &req); err != nil {
			shared.Err(w, 400, "bad_request")
			return
		}
		if req.AmountMinor <= 0 {
			shared.Err(w, 400, "amount_must_be_positive")
			return
		}
		if req.Currency == "" {
			req.Currency = "NGN"
		}

		idem := r.Header.Get("Idempotency-Key")

		// --- Idempotency gate ---
		// SETNX wins the race or loses it. Losers replay the stored result.
		if idem != "" {
			claimed, err := shared.SetNXJSON(rdb, "idem:"+idem,
				shared.J{"status": "in_progress", "instance": shared.InstanceID},
				24*time.Hour)
			if err != nil {
				shared.Err(w, 503, "store_unavailable")
				return
			}
			if !claimed {
				var prior payment
				ok, _ := shared.GetJSON(rdb, "idem:"+idem, &prior)
				if ok && prior.ID != "" {
					w.Header().Set("Idempotent-Replay", "true")
					shared.WriteJSON(w, 200, prior)
					return
				}
				shared.Err(w, 409, "request_in_progress")
				return
			}
		}

		p := payment{
			ID:             "pay_" + fmt.Sprint(time.Now().UnixNano()),
			AccountID:      req.AccountID,
			AmountMinor:    req.AmountMinor,
			Currency:       req.Currency,
			Status:         "pending",
			IdempotencyKey: idem,
			CreatedAt:      time.Now().UTC().Format(time.RFC3339),
			ServedBy:       shared.InstanceID,
		}

		reqID := r.Header.Get("X-Request-ID")

		// 1. Debit the account
		code, err := post(accountURL+"/internal/accounts/debit", reqID, shared.J{
			"account_id":   req.AccountID,
			"amount_minor": req.AmountMinor,
		})
		if err != nil || code >= 300 {
			p.Status = "failed"
			if idem != "" {
				shared.SetJSON(rdb, "idem:"+idem, p, 24*time.Hour)
			}
			if code == 402 {
				shared.Err(w, 402, "insufficient_funds")
				return
			}
			shared.Err(w, 502, "account_service_unavailable")
			return
		}

		// 2. Write the ledger entry
		code, err = post(ledgerURL+"/internal/ledger/entries", reqID, shared.J{
			"payment_id":   p.ID,
			"account_id":   p.AccountID,
			"amount_minor": p.AmountMinor,
			"currency":     p.Currency,
			"direction":    "debit",
		})
		if err != nil || code >= 300 {
			p.Status = "failed"
			if idem != "" {
				shared.SetJSON(rdb, "idem:"+idem, p, 24*time.Hour)
			}
			shared.Err(w, 502, "ledger_service_unavailable")
			return
		}

		p.Status = "succeeded"

		// 3. Notify — SYNCHRONOUS ON PURPOSE.
		// This is the coupling you will later feel and then fix with a queue.
		post(notifyURL+"/internal/notify", reqID, shared.J{
			"event":        "payment.succeeded",
			"payment_id":   p.ID,
			"account_id":   p.AccountID,
			"amount_minor": p.AmountMinor,
		})

		shared.SetJSON(rdb, "payment:"+p.ID, p, 0)
		if idem != "" {
			shared.SetJSON(rdb, "idem:"+idem, p, 24*time.Hour)
		}

		shared.WriteJSON(w, 201, p)
	}))

	// GET /api/v1/payments/{id}
	mux.HandleFunc("/api/v1/payments/", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Path[len("/api/v1/payments/"):]
		var p payment
		found, _ := shared.GetJSON(rdb, "payment:"+id, &p)
		if !found {
			shared.Err(w, 404, "payment_not_found")
			return
		}
		shared.WriteJSON(w, 200, p)
	}))

	shared.Serve(mux, "8080")
}

func post(url, reqID string, body any) (int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", url, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}