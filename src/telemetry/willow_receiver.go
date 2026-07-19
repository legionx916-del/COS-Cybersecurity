package telemetry
import ("encoding/json"; "fmt"; "sync"; "time")
type WillowEvent struct { EventID string `json:"event_id"`; Source string `json:"source"`; Payload json.RawMessage `json:"payload"`; ReceivedAt time.Time `json:"received_at"` }
type WillowReceiver struct { mu sync.Mutex; events []WillowEvent; notify chan struct{} }
func NewWillowReceiver() *WillowReceiver { return &WillowReceiver{events:make([]WillowEvent,0,64), notify:make(chan struct{},1)} }
func (r *WillowReceiver) Ingest(id, src string, p []byte) error { if !json.Valid(p) { return fmt.Errorf("invalid json") }; r.mu.Lock(); defer r.mu.Unlock(); r.events = append(r.events, WillowEvent{EventID:id, Source:src, Payload:json.RawMessage(p), ReceivedAt:time.Now().UTC()}); select { case r.notify <- struct{}{}: default: }; return nil }
