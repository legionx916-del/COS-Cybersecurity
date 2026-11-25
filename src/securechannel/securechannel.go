package securechannel

import (
    "log"
    "COS-Cybersecurity/src/logrouter"
)

// Open records that the secure-channel stub was invoked for targetEndpoint.
//
// No TCP/TLS/PQC session is negotiated here: the runtime has no post-quantum
// key exchange implementation linked, so reporting an established "encrypted
// PQC link" would be false. The call is kept so callers and telemetry keep the
// same shape once a real transport is wired in.
func Open(targetEndpoint string) {
    logrouter.Emit("SECURE_CHAN", "TUNNEL_STUB", "Secure-channel stub invoked for: "+targetEndpoint+" (no session negotiated)")
    log.Printf("[i] Secure-channel stub invoked for [%s]; no cryptographic session is established", targetEndpoint)
}
