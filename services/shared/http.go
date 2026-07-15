package shared

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

type J map[string]any

var (
	InstanceID  = Env("INSTANCE_ID", "unknown")
	Version     = Env("APP_VERSION", "1.0")
	ServiceName = Env("SERVICE_NAME", "svc")
)

func Env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func EnvInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}

func WriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func Err(w http.ResponseWriter, code int, msg string) {
	WriteJSON(w, code, J{"error": msg, "instance": InstanceID})
}

func Decode(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(v)
}

// Identify stamps every response so you can see which replica answered.
func Identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Served-By", InstanceID)
		w.Header().Set("X-App-Version", Version)
		w.Header().Set("X-Service", ServiceName)
		next.ServeHTTP(w, r)
	})
}

// AccessLog prints one JSON line per request, carrying the request ID
// injected by HAProxy so you can trace a call across all five services.
func AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		line, _ := json.Marshal(J{
			"ts":       time.Now().Format(time.RFC3339),
			"svc":      ServiceName,
			"instance": InstanceID,
			"method":   r.Method,
			"path":     r.URL.Path,
			"status":   sw.code,
			"dur_ms":   time.Since(start).Milliseconds(),
			"req_id":   r.Header.Get("X-Request-ID"),
		})
		log.Println(string(line))
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int) {
	s.code = c
	s.ResponseWriter.WriteHeader(c)
}

// Serve wires up the standard middleware chain and blocks.
func Serve(mux *http.ServeMux, port string) {
	h := AccessLog(Identify(mux))
	log.Printf("svc=%s instance=%s version=%s listening :%s",
		ServiceName, InstanceID, Version, port)
	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      h,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  90 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}