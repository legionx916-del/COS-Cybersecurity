package runtime

import (
	"fmt"
	"testing"
)

func TestStrategicDecisionLayer(t *testing.T) {
	engine := NewThreatCollapseEngine()

	// Simulating an incoming high-entropy anomaly matrix
	fmt.Println("Evaluating incoming threat vector matrix...")
	anomalyEntropy := 0.89 
	qubitAllocation := 2

	// Branching Decision: Determine if quantum assistance is needed
	if anomalyEntropy > 0.70 {
		fmt.Println("[Decision Layer] High entropy detected. Routing to Threat-Vector Collapse Engine via QVM...")
		
		state, confidence, err := engine.CollapseStatevector(anomalyEntropy, qubitAllocation)
		if err != nil {
			fmt.Printf("Quantum evaluation failed, falling back to classical safety policy: %v\n", err)
			return
		}

		fmt.Printf("[Decision Layer] Quantum simulation collapsed to state: %s (Confidence: %.2f%%)\n", state, confidence*100)

		// Engine Selection Routing based on state collapse
		switch state {
		case "11":
			fmt.Println("[Routing Decision] High threat convergence confirmed. Escalate to: ISI Debate Engine (Weight: Max).")
		case "00":
			fmt.Println("[Routing Decision] Entanglement broken / Neutral state. Route to: Legion Synthesis Pipeline.")
		default:
			fmt.Println("[Routing Decision] Indeterminate state. Route to: Classical Policy Evaluator.")
		}
	} else {
		fmt.Println("[Decision Layer] Low entropy. Routing directly to standard Capability Gating.")
	}
}
