package consensus

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"
)

type AgentProposal struct {
	AgentID    string  `json:"agent_id"`
	Payload    string  `json:"payload"`
	Confidence float64 `json:"confidence"`
}

type ConsensusEngine struct {
	MinimumConfidence float64
}

type GovernanceReceipt struct {
	FinalState string  `json:"final_state"`
	StateHash  string  `json:"state_hash"`
	Confidence float64 `json:"confidence"`
	Timestamp  int64   `json:"timestamp"`
	Verified   bool    `json:"verified"`
}

func NewConsensusEngine(minConfidence float64) *ConsensusEngine {
	return &ConsensusEngine{MinimumConfidence: minConfidence}
}

func (ce *ConsensusEngine) EvaluateProposals(ctx context.Context, proposals []AgentProposal) (*GovernanceReceipt, error) {
	if len(proposals) == 0 {
		return nil, fmt.Errorf("zero proposals submitted to verification mesh")
	}

	var combinedPayloads []string
	var totalConfidence float64

	for _, prop := range proposals {
		combinedPayloads = append(combinedPayloads, prop.Payload)
		totalConfidence += prop.Confidence
	}

	avgConfidence := totalConfidence / float64(len(proposals))
	finalSynthesis := strings.Join(combinedPayloads, " | Synthesized: ")

	hasher := sha256.New()
	hasher.Write([]byte(fmt.Sprintf("%d-%f-%s", time.Now().UnixNano(), avgConfidence, finalSynthesis)))
	stateHash := hex.EncodeToString(hasher.Sum(nil))

	isVerified := avgConfidence >= ce.MinimumConfidence && !strings.Contains(finalSynthesis, "MALFORMED_STATE")

	return &GovernanceReceipt{
		FinalState: finalSynthesis,
		StateHash:  stateHash,
		Confidence: math.Round(avgConfidence*100) / 100,
		Timestamp:  time.Now().Unix(),
		Verified:   isVerified,
	}, nil
}
