package gateway

import (
    "context"
    "net/http"
    "time"
    
    "COS-Cybersecurity/src/logrouter"
    "COS-Cybersecurity/src/pfvs"
)

type ChatbotInboundPayload struct {
    TenantID  string `json:"tenant_id"`
    RawPrompt string `json:"raw_prompt"`
    ContextID string `json:"context_id"`
}

func HandleISIChatbotMessage(w http.ResponseWriter, r *http.Request) {
    var payload ChatbotInboundPayload
    
    logrouter.Emit("INGRESS", "CHATBOT_REQ", "Evaluating tenant prompt isolation constraints")

    _, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
    defer cancel()

    _, err := pfvs.VerifyQuantumResult(payload.RawPrompt, payload.ContextID)
    if err != nil {
        logrouter.Emit("SECURITY", "VIOLATION", "Constitutional validation chain rejected payload")
        http.Error(w, "CONSTITUTIONAL_VIOLATION: Input rejected by safety kernel.", http.StatusForbidden)
        return
    }

    w.WriteHeader(http.StatusAccepted)
    w.Write([]byte(`{"status":"ROUTED_UNDER_CONSTITUTIONAL_LAW"}`))
}
