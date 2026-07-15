package main

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"edgelab/shared"
)

var keyFmt = regexp.MustCompile(`^zk_(live|test)_[A-Za-z0-9]{8,}$`)

type keyRecord struct {
	Key       string `json:"key"`
	Tier      string `json:"tier"`
	AccountID string `json:"account_id"`
}

func main() {
	c := shared.NewChaos()
	rdb := shared.NewRedis()
	mux := http.NewServeMux()
	c.Mount(mux)

	// Seed keys so the lab works out of the box.
	for _, k := range []keyRecord{
		{"zk_live_free0001", "free", "acct_1001"},
		{"zk_live_pro00001", "pro", "acct_1002"},
		{"zk_live_ent00001", "enterprise", "acct_1003"},
	} {
		shared.SetJSON(rdb, "apikey:"+k.Key, k, 0)
	}

	// POST /api/v1/auth/keys — issue a new key
	mux.HandleFunc("/api/v1/auth/keys", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			shared.Err(w, 405, "method_not_allowed")
			return
		}
		rec := keyRecord{
			Key:       "zk_live_" + randStr(12),
			Tier:      "free",
			AccountID: "acct_" + randStr(4),
		}
		if err := shared.SetJSON(rdb, "apikey:"+rec.Key, rec, 0); err != nil {
			shared.Err(w, 503, "store_unavailable")
			return
		}
		shared.WriteJSON(w, 201, rec)
	}))

	// GET /validate — for Nginx auth_request. Bare status, headers only.
	mux.HandleFunc("/validate", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-Key")
		if key == "" {
			key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		if !keyFmt.MatchString(key) {
			w.WriteHeader(401)
			return
		}
		var rec keyRecord
		found, err := shared.GetJSON(rdb, "apikey:"+key, &rec)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if !found {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("X-Account-Id", rec.AccountID)
		w.Header().Set("X-Api-Tier", rec.Tier)
		w.WriteHeader(200)
	}))

	// GET /api/v1/auth/whoami — same check, with a body
	mux.HandleFunc("/api/v1/auth/whoami", c.Wrap(func(w http.ResponseWriter, r *http.Request) {
		var rec keyRecord
		found, _ := shared.GetJSON(rdb, "apikey:"+r.Header.Get("X-API-Key"), &rec)
		if !found {
			shared.Err(w, 401, "invalid_api_key")
			return
		}
		shared.WriteJSON(w, 200, rec)
	}))

	shared.Serve(mux, "8080")
}

func randStr(n int) string {
	const cs = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	seed := time.Now().UnixNano()
	for i := range b {
		seed = seed*6364136223846793005 + 1442695040888963407
		idx := (seed >> 33) % int64(len(cs))
		if idx < 0 {
			idx = -idx
		}
		b[i] = cs[idx]
	}
	return string(b)
}