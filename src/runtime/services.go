package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type ServiceClient struct {
	Client *http.Client
}

func NewServiceClient() *ServiceClient {
	return &ServiceClient{
		Client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (s *ServiceClient) CallISIDebate(quantumWeight float64) (float64, error) {
	url := "http://127.0.0.1:8080/chat"
	reqBody, _ := json.Marshal(map[string]interface{}{
		"message":  fmt.Sprintf("Quantum prior: %.4f", quantumWeight),
		"business": "security",
	})

	resp, err := s.Client.Post(url, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return 0.5, err
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0.5, err
	}

	conf, ok := result["confidence"].(float64)
	if !ok {
		return 0.5, nil
	}
	return conf, nil
}

func (s *ServiceClient) CallLegionSynthesis(quantumWeight, isiConf float64) (float64, error) {
	url := "http://127.0.0.1:8081/synthesis"
	reqBody, _ := json.Marshal(map[string]float64{
		"quantum_weight": quantumWeight,
		"isi_confidence": isiConf,
	})

	resp, err := s.Client.Post(url, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return 0.5, err
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0.5, err
	}

	align, ok := result["alignment"].(float64)
	if !ok {
		return 0.5, nil
	}
	return align, nil
}

func (s *ServiceClient) CallPolicyEngine(quantumWeight, isiConf, legionAlign float64) (float64, error) {
	url := "http://127.0.0.1:8082/policy"
	reqBody, _ := json.Marshal(map[string]float64{
		"quantum_weight":   quantumWeight,
		"isi_confidence":   isiConf,
		"legion_alignment": legionAlign,
	})

	resp, err := s.Client.Post(url, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return 0.5, err
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0.5, err
	}

	risk, ok := result["risk"].(float64)
	if !ok {
		return 0.5, nil
	}
	return risk, nil
}
