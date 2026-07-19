package isi

import (
	"context"
	"fmt"
	"COS-Cybersecurity/runtime/consensus"
)

type ISIEngine struct {
	RuntimeActive bool
}

func NewISIEngine() *ISIEngine {
	return &ISIEngine{RuntimeActive: true}
}

func (ie *ISIEngine) ExecuteVerifiedState(ctx context.Context, receipt *consensus.GovernanceReceipt) (string, error) {
	if !ie.RuntimeActive {
		return "", fmt.Errorf("isi hardware engine offline")
	}

	if !receipt.Verified {
		return "", fmt.Errorf("state block failed formal verification criteria | hash: %s", receipt.StateHash)
	}

	executionPayload := fmt.Sprintf("CRITICAL_EXEC_OK: State signed with verification hash [%s] at timestamp %d", receipt.StateHash, receipt.Timestamp)
	return executionPayload, nil
}
