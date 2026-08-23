package runtime

import (
	"fmt"
	"sync"
)

type UTVCDecision struct {
	QuantumWeight   float64 `json:"quantum_weight"`
	ISIDebateScore  float64 `json:"isi_confidence"`
	LegionAlignment float64 `json:"legion_alignment"`
	PolicyRiskScore float64 `json:"policy_risk"`
	CapabilityGate  bool    `json:"capability_gate"`
	LeaseValid      bool    `json:"lease_valid"`
	FinalAction     string  `json:"final_action"`
}

type UTVCEngine struct {
	QuantumEngine *ThreatCollapseEngine
	Bindings      *ServiceClient
}

func NewUTVCEngine() *UTVCEngine {
	return &UTVCEngine{
		QuantumEngine: NewThreatCollapseEngine(),
		Bindings:      NewServiceClient(),
	}
}

func (u *UTVCEngine) Unify(entropy float64, qubits int, capGate bool, leaseActive bool) (*UTVCDecision, error) {
	_, qWeight, err := u.QuantumEngine.CollapseStatevector(entropy, qubits)
	if err != nil {
		return nil, fmt.Errorf("utvc quantum alignment failed: %w", err)
	}

	var wg sync.WaitGroup
	var isiConf, legionAlign, policyRisk float64
	
	isiConf = 0.5
	legionAlign = 0.5
	policyRisk = 0.5

	wg.Add(1)
	go func() {
		defer wg.Done()
		if val, err := u.Bindings.CallISIDebate(qWeight); err == nil {
			isiConf = val
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		if val, err := u.Bindings.CallLegionSynthesis(qWeight, 0.5); err == nil {
			legionAlign = val
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		if val, err := u.Bindings.CallPolicyEngine(qWeight, 0.5, 0.5); err == nil {
			policyRisk = val
		}
	}()

	wg.Wait()

	decision := &UTVCDecision{
		QuantumWeight:   qWeight,
		ISIDebateScore:  isiConf,
		LegionAlignment: legionAlign,
		PolicyRiskScore: policyRisk,
		CapabilityGate:  capGate,
		LeaseValid:      leaseActive,
		FinalAction:     "allow",
	}

	u_tvc := (decision.QuantumWeight * 0.30) +
		(decision.ISIDebateScore * 0.25) +
		(decision.LegionAlignment * 0.25) +
		((1.0 - decision.PolicyRiskScore) * 0.20)

	if !decision.CapabilityGate || !decision.LeaseValid {
		decision.FinalAction = "escalate"
		return decision, nil
	}

	if u_tvc >= 0.60 {
		decision.FinalAction = "escalate"
	} else if u_tvc >= 0.40 {
		decision.FinalAction = "monitor"
	} else {
		decision.FinalAction = "allow"
	}

	return decision, nil
}
