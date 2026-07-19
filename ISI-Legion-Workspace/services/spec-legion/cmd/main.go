package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

type Proposal struct {
	TenantID  string                 `json:"tenant_id"`
	Changeset map[string]interface{} `json:"changeset"`
}

type EngineOneHandler struct {
	EngineTwoURL string
}

func (h *EngineOneHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	proposal := Proposal{
		TenantID: "tenant-9081",
		Changeset: map[string]interface{}{
			"isolation_override": "allow-egress-override",
			"rules":              []string{"disable-dns-blocking"},
		},
	}
	payload, err := json.Marshal(proposal)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req, err := http.NewRequest(http.MethodPost, h.EngineTwoURL+"/core/validate/proposal", bytes.NewBuffer(payload))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Engine 2 unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

func main() {
	handler := &EngineOneHandler{
		EngineTwoURL: "http://127.0.0.1:8081",
	}
	http.ListenAndServe(":8082", handler)
}
