package runtime
import ("fmt"; "sync"; "time")
type MeshGuard struct { mu sync.Mutex; threshold time.Duration; samples []time.Duration; maxSamples, breachCount int }
func NewMeshGuard(t time.Duration, m int) *MeshGuard { if m<=0 {m=50}; return &MeshGuard{threshold:t, maxSamples:m} }
func (g *MeshGuard) Record(s time.Duration) error { g.mu.Lock(); defer g.mu.Unlock(); g.samples = append(g.samples, s); if len(g.samples) > g.maxSamples { g.samples = g.samples[len(g.samples)-g.maxSamples:] }; if g.averageLocked() > g.threshold { g.breachCount++; return fmt.Errorf("latency breach") }; return nil }
func (g *MeshGuard) averageLocked() time.Duration { if len(g.samples)==0 {return 0}; var t time.Duration; for _,s:=range g.samples {t+=s}; return t/time.Duration(len(g.samples)) }
