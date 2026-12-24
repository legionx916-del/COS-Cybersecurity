// Section 1 — Unified ingestion type layout.
//
// Every telemetry point is compiled into a canonical entity so that the same
// external IP seen by a network sensor and the socket opened on a local host
// converge on one graph node ID.
package ontology

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
)

type EngineClass uint8

const (
	ClassNetwork  EngineClass = 1 // Suricata, Zeek
	ClassHost     EngineClass = 2 // Wazuh, Sysmon
	ClassMobile   EngineClass = 3 // Android Runtime
	ClassAnalysis EngineClass = 4 // MobSF, YARA Static
)

func (c EngineClass) String() string {
	switch c {
	case ClassNetwork:
		return "network"
	case ClassHost:
		return "host"
	case ClassMobile:
		return "mobile"
	case ClassAnalysis:
		return "analysis"
	default:
		return "unknown"
	}
}

type CanonicalEntityType string

const (
	EntityIpAddress      CanonicalEntityType = "IP"
	EntityProcessLineage CanonicalEntityType = "PROCESS"
	EntityFileHash       CanonicalEntityType = "HASH"
	EntityUserAccount    CanonicalEntityType = "USER"
)

// Entity is the uniform, source-independent form of a telemetry subject.
type Entity struct {
	Type  CanonicalEntityType `json:"type"`
	Value string              `json:"value"`
}

// NormaliseValue applies the per-type canonicalisation rules.
func NormaliseValue(t CanonicalEntityType, raw string) string {
	v := strings.TrimSpace(raw)
	switch t {
	case EntityIpAddress:
		if ip := net.ParseIP(v); ip != nil {
			return ip.String()
		}
		return strings.ToLower(v)
	case EntityFileHash, EntityUserAccount, EntityProcessLineage:
		return strings.ToLower(v)
	default:
		return v
	}
}

// CompileEntity builds a canonical entity from a raw field.
func CompileEntity(t CanonicalEntityType, raw string) Entity {
	return Entity{Type: t, Value: NormaliseValue(t, raw)}
}

// GraphID is the deterministic node identifier: a type-prefixed SHA-256.
func (e Entity) GraphID() string {
	sum := sha256.Sum256([]byte(strings.ToUpper(string(e.Type)) + ":" + e.Value))
	return string(e.Type) + ":" + hex.EncodeToString(sum[:16])
}

func (e Entity) String() string {
	return fmt.Sprintf("%s(%s)", e.Type, e.Value)
}

// Event is one normalised telemetry record from any engine.
type Event struct {
	EngineClass EngineClass             `json:"engine_class"`
	Engine      string                  `json:"engine"`
	Sequence    uint64                  `json:"sequence"`
	TimestampMS int64                   `json:"timestamp_ms"`
	Subject     Entity                  `json:"subject"`
	Properties  map[string]interface{}  `json:"properties,omitempty"`
}
