# ISI = COS — Advanced Defense Architecture
Michael Lopez. ISI is the mind, COS is the cybersecurity built around that mind.
Primary home: COS-Cybersecurity repo. Nexora integration second (ISI inside Nexora).
Eight layers, six domains, three cross-cutting capabilities (unified authority,
controlled autonomous response, continuous verification). Decisions APPROVE /
DENY / QUARANTINE / CIRCUIT_BREAK / HOLD, fail-closed, hash-chained audit.
Scanners (Wazuh, Suricata, YARA, Greenbone, Trivy, ClamAV) are evidence
producers only, honest NOT_CONNECTED until connected; they never publish,
delete, disable or modify production. No paid antivirus — we make our own.
Agent non-escalation: no self-permission, self-approval, COS disable, or
self-authorized external actions. Acceptance: unauthorized blocked, suspicious
quarantined, agents cannot bypass, prompt injection tested, circuit breakers
scoped, audit tamper detected, existing functionality preserved.
