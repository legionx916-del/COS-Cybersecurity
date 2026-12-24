// Command gateway serves the threat-scoring pipeline on :8082.
//
// The Python ISI bridge (app/isi.py) calls POST /evaluate before any message
// reaches a model, so rate limiting and payload detection happen in Go.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"

	"cos/analytics"
)

const MaxBodySize = 1 << 20 // 1MB cap

func main() {
	cfg := analytics.GetDefaultConfig()
	rl := analytics.NewTokenBucket(cfg.Limits.Capacity, cfg.Limits.RefillRate, cfg.Limits.Interval)
	pipeline := &analytics.Pipeline{ScoringConfig: cfg.Scoring, RateLimiter: rl, PatternRules: cfg.Rules}
	ledger := analytics.NewInMemoryLedger(1024)
	worker := &analytics.AuditWorker{Ledger: ledger, Quit: make(chan struct{})}
	worker.Start()

	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ONLINE"}`))
	})

	mux.HandleFunc("/evaluate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodySize))
		if err != nil {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		var in struct {
			IP, Path, Method, Payload, AccountID string
		}
		if err := json.Unmarshal(body, &in); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if in.IP == "" {
			in.IP = r.RemoteAddr
		}
		req := analytics.RequestContext{IP: in.IP, Path: in.Path, Method: in.Method, Body: in.Payload, AccountID: in.AccountID, Time: time.Now()}
		action := pipeline.Evaluate(req)

		ledger.Commit(analytics.AuditEvent{
			Timestamp: req.Time.Unix(), RemoteIP: req.IP, Path: req.Path, Method: req.Method,
			AccountID: in.AccountID, AssignedTier: analytics.TierString(action.Tier),
			CalculatedScore: action.Score, TriggeredSignals: action.Signals,
		})

		resp, _ := json.Marshal(map[string]interface{}{
			"tier": analytics.TierString(action.Tier), "score": action.Score, "signals": action.Signals,
		})
		w.Header().Set("Content-Type", "application/json")
		w.Write(resp)
	})

	srv := &http.Server{Addr: ":8082", Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	log.Println("COS Analytics Gateway listening on :8082")
	log.Fatal(srv.ListenAndServe())
}
