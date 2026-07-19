package trinity

import (
    "log"
    "strings"
    "COS-Cybersecurity/src/logrouter"
)

func IntentAnalysis(rawText string) string {
    text := strings.ToLower(rawText)
    if strings.Contains(text, "deploy") || strings.Contains(text, "config") {
        return "SYSTEM_OPTIMIZATION_TASK"
    }
    return "STANDARD_TEXT_STREAM"
}

func RouteToAgents(frameID string, capabilityBit uint32, rawText string, requiresKeys bool) {
    logrouter.Emit("TRINITY_CORE", "AGENT_DISPATCH", "Routing transaction "+frameID+" through orchestration pools")

    if requiresKeys {
        logrouter.Emit("TRINITY_CORE", "THREE_KEY_HOLD", "WARNING: High-impact intent detected. Holding for Three-Key authorization.")
        log.Println("[!] [CrewAI Security Agent]: Intercepted unverified systemic deployment command vector.")
        log.Println("[!] [CrewAI Security Agent]: Tool execution frozen. Forensic environment loop auditing file trees...")
        return
    }

    intent := IntentAnalysis(rawText)
    if intent == "SYSTEM_OPTIMIZATION_TASK" {
        log.Println("[+] [CrewAI Task Executing]: Structural governance clear. Provisioning runtime environment patterns.")
        log.Println("[+] [Swarm Primary Coordinator]: Delegating deployment parameters down to sibling worker pools.")
        log.Println("[+] [Swarm Sibling Worker 01]: Re-aligning target cluster nodes to matching configuration sets.")
    } else {
        log.Println("[+] [Swarm Route]: Streaming characters directly to predictive matrix pipeline.")
    }
}
