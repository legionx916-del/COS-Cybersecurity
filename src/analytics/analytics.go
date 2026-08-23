package analytics

import (
	"encoding/json"
	"log"
	"regexp"
	"sync"
	"time"
)

type SignalID string
type ResponseTier int

const (
	TierLog ResponseTier = iota
	TierWarn
	TierThrottle
	TierBlock
)

func TierString(t ResponseTier) string {
	switch t {
	case TierLog:
		return "log"
	case TierWarn:
		return "warn"
	case TierThrottle:
		return "throttle"
	case TierBlock:
		return "block"
	default:
		return "unknown"
	}
}

type Signal struct {
	ID         SignalID          `json:"id"`
	Severity   float64           `json:"severity"`
	Confidence float64           `json:"confidence"`
	Metadata   map[string]string `json:"metadata"`
}

type ThreatEvaluation struct {
	Score           float64
	Signals         []Signal
	RecommendedTier ResponseTier
}

type ScoringConfig struct {
	BaseScore      float64
	TierThresholds map[ResponseTier]float64
	SignalWeights  map[SignalID]float64
}

var tierOrder = []ResponseTier{TierLog, TierWarn, TierThrottle, TierBlock}

func EvaluateThreat(signals []Signal, cfg ScoringConfig) ThreatEvaluation {
	score := cfg.BaseScore
	for _, s := range signals {
		if w, ok := cfg.SignalWeights[s.ID]; ok {
			score += w * s.Severity * s.Confidence
		}
	}
	tier := TierLog
	for _, t := range tierOrder {
		if score >= cfg.TierThresholds[t] {
			tier = t
		}
	}
	return ThreatEvaluation{Score: score, Signals: signals, RecommendedTier: tier}
}

type PayloadContext struct {
	Path, Field, Value, Method string
}

type PatternRule struct {
	ID                   SignalID
	Regex                *regexp.Regexp
	Severity, Confidence float64
}

var DefaultRules = []PatternRule{
	{ID: "signal.payload.sqli", Regex: regexp.MustCompile(`(?i)(union\s+select|information_schema|or\s+1=1|sleep\()`), Severity: 0.9, Confidence: 0.95},
	{ID: "signal.payload.xss", Regex: regexp.MustCompile(`(?i)<script|onerror=|javascript:`), Severity: 0.8, Confidence: 0.9},
	{ID: "signal.payload.path_traversal", Regex: regexp.MustCompile(`\.\./`), Severity: 0.7, Confidence: 0.9},
}

func DetectPatterns(ctx PayloadContext, rules []PatternRule) []Signal {
	var signals []Signal
	for _, r := range rules {
		if r.Regex.MatchString(ctx.Value) {
			signals = append(signals, Signal{ID: r.ID, Severity: r.Severity, Confidence: r.Confidence,
				Metadata: map[string]string{"field": ctx.Field, "path": ctx.Path, "method": ctx.Method}})
		}
	}
	return signals
}

type RateLimiter interface {
	Allow(key string, now time.Time) bool
}

type TokenBucket struct {
	Capacity, RefillRate int
	Interval             time.Duration
	mu                   sync.Mutex
	buckets              map[string]*bucketState
}

type bucketState struct {
	tokens     int
	lastRefill time.Time
}

func NewTokenBucket(capacity, refillRate int, interval time.Duration) *TokenBucket {
	return &TokenBucket{Capacity: capacity, RefillRate: refillRate, Interval: interval, buckets: make(map[string]*bucketState)}
}

func (tb *TokenBucket) Allow(key string, now time.Time) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	b, ok := tb.buckets[key]
	if !ok {
		b = &bucketState{tokens: tb.Capacity, lastRefill: now}
		tb.buckets[key] = b
	}
	elapsed := now.Sub(b.lastRefill)
	if elapsed >= tb.Interval {
		refillUnits := int(elapsed / tb.Interval)
		b.tokens += refillUnits * tb.RefillRate
		if b.tokens > tb.Capacity {
			b.tokens = tb.Capacity
		}
		b.lastRefill = now
	}
	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}

func DetectRateLimit(ip string, rl RateLimiter, now time.Time) []Signal {
	if !rl.Allow(ip, now) {
		return []Signal{{ID: "signal.rate.limit.exceeded", Severity: 0.8, Confidence: 0.95, Metadata: map[string]string{"ip": ip}}}
	}
	return nil
}

type RequestContext struct {
	IP, Path, Method, Body, AccountID string
	Time                              time.Time
}

type ResponseAction struct {
	Score   float64
	Tier    ResponseTier
	Signals []Signal
}

type Pipeline struct {
	ScoringConfig ScoringConfig
	RateLimiter   RateLimiter
	PatternRules  []PatternRule
}

func (p *Pipeline) Evaluate(req RequestContext) ResponseAction {
	var signals []Signal
	signals = append(signals, DetectRateLimit(req.IP, p.RateLimiter, req.Time)...)
	signals = append(signals, DetectPatterns(PayloadContext{Path: req.Path, Field: "body", Value: req.Body, Method: req.Method}, p.PatternRules)...)
	eval := EvaluateThreat(signals, p.ScoringConfig)
	return ResponseAction{Score: eval.Score, Tier: eval.RecommendedTier, Signals: eval.Signals}
}

type AuditEvent struct {
	Timestamp        int64    `json:"timestamp"`
	RemoteIP         string   `json:"remote_ip"`
	Path             string   `json:"path"`
	Method           string   `json:"method"`
	AccountID        string   `json:"account_id,omitempty"`
	AssignedTier     string   `json:"assigned_tier"`
	CalculatedScore  float64  `json:"calculated_score"`
	TriggeredSignals []Signal `json:"triggered_signals"`
}

type SecurityAuditLedger interface {
	Commit(event AuditEvent)
}

type InMemoryLedger struct {
	Events chan AuditEvent
}

func NewInMemoryLedger(buffer int) *InMemoryLedger {
	return &InMemoryLedger{Events: make(chan AuditEvent, buffer)}
}

func (l *InMemoryLedger) Commit(event AuditEvent) {
	select {
	case l.Events <- event:
	default:
		b, err := json.Marshal(event)
		if err != nil {
			log.Printf("security_audit_drop: %+v", event)
			return
		}
		log.Printf("security_audit_drop: %s", string(b))
	}
}

type AuditWorker struct {
	Ledger *InMemoryLedger
	Quit   chan struct{}
}

func (w *AuditWorker) Start() {
	go func() {
		for {
			select {
			case event := <-w.Ledger.Events:
				data, _ := json.MarshalIndent(event, "", "  ")
				log.Printf("[AUDIT] %s\n", string(data))
			case <-w.Quit:
				return
			}
		}
	}()
}

type CompleteConfig struct {
	Scoring ScoringConfig
	Limits  RateLimitConfig
	Rules   []PatternRule
}

type RateLimitConfig struct {
	Capacity, RefillRate int
	Interval             time.Duration
}

func GetDefaultConfig() CompleteConfig {
	return CompleteConfig{
		Scoring: ScoringConfig{
			BaseScore: 0.0,
			TierThresholds: map[ResponseTier]float64{TierLog: 0.0, TierWarn: 0.3, TierThrottle: 0.6, TierBlock: 0.8},
			SignalWeights: map[SignalID]float64{
				"signal.rate.limit.exceeded":    0.65,
				"signal.payload.sqli":           0.85,
				"signal.payload.xss":            0.75,
				"signal.payload.path_traversal": 0.70,
			},
		},
		Limits: RateLimitConfig{Capacity: 100, RefillRate: 10, Interval: time.Second},
		Rules:  DefaultRules,
	}
}
