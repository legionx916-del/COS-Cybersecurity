package netstack

import (
    "log"
    "COS-Cybersecurity/src/logrouter"
)

// Init initializes the mesh layer's bookkeeping.
//
// There is no Kyber/ML-KEM implementation linked into the runtime, so this
// reports the layer as a registered placeholder rather than an active
// quantum-resistant channel.
func Init() {
    logrouter.Emit("NETSTACK", "PQC_PLACEHOLDER", "PQC mesh layer registered as a placeholder; no key exchange is performed")
    log.Println("[i] PQC mesh layer registered (placeholder): no quantum-resistant channel is negotiated by this build.")
}
