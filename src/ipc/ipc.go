package ipc

import (
    "crypto/subtle"
    "log"
    "net"
    "os"
    "path/filepath"
    "strings"
    "sync"
    
    "COS-Cybersecurity/src/logrouter"
    "COS-Cybersecurity/src/pfvs"
    "COS-Cybersecurity/src/packetrouter"
    "COS-Cybersecurity/src/trinity"
    "COS-Cybersecurity/src/predictive"
)

const SocketPath = "/tmp/cos_runtime.sock"

type SafetyLatch struct {
    mu             sync.Mutex
    KeysAuthorized bool
}

var SystemLatch = &SafetyLatch{KeysAuthorized: false}

// adminSignatureEnv names the environment variable holding the three-key
// release signature. It is read at call time so no release credential is
// compiled into the binary.
const adminSignatureEnv = "COS_ADMIN_SIGNATURE"

// validateAdminSignature compares a presented token against the configured
// release signature in constant time. When no signature is configured, every
// release attempt is refused instead of falling back to a built-in token.
func validateAdminSignature(token string) bool {
    expected := os.Getenv(adminSignatureEnv)
    if expected == "" || token == "" {
        return false
    }
    return subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
}

func StartListener() {
    logrouter.Emit("KEYBOARD_IPC", "SOCKET_INIT", "Initializing standard smart keyboard socket link: "+SocketPath)

    if os.Getenv(adminSignatureEnv) == "" {
        logrouter.Emit("SECURITY", "ADMIN_SIG_UNSET", adminSignatureEnv+" is not set; three-key release is disabled")
    }

    if err := os.RemoveAll(SocketPath); err != nil {
        log.Printf("[-] Warning: Failed to clear old socket path: %v", err)
    }

    if err := os.MkdirAll(filepath.Dir(SocketPath), 0755); err != nil {
        log.Fatalf("[-] Fatal: Keyboard structure directory allocation failed: %v", err)
    }

    listener, err := net.Listen("unix", SocketPath)
    if err != nil {
        log.Fatalf("[-] Fatal: Keyboard Socket binding initialization failed: %v", err)
    }

    if err := os.Chmod(SocketPath, 0660); err != nil {
        log.Printf("[-] Warning: Restricting socket access permission flags failed: %v", err)
    }

    log.Println("[+] Integrated Smart Keyboard Link online. Awaiting typing streams...")

    go func() {
        defer listener.Close()
        for {
            conn, err := listener.Accept()
            if err != nil {
                continue
            }
            go handleConnection(conn)
        }
    }()
}

func handleConnection(conn net.Conn) {
    defer conn.Close()
    
    buf := make([]byte, 1024)
    n, err := conn.Read(buf)
    if err != nil || n == 0 {
        return
    }

    rawPayload := string(buf[:n])

    // Route A: Check if inbound data is a Three-Key administrative authorization key signature
    if strings.HasPrefix(rawPayload, "SIGN_RELEASE:") {
        token := strings.TrimSpace(strings.TrimPrefix(rawPayload, "SIGN_RELEASE:"))
        if validateAdminSignature(token) {
            SystemLatch.mu.Lock()
            SystemLatch.KeysAuthorized = true
            SystemLatch.mu.Unlock()
            logrouter.Emit("SECURITY", "THREE_KEY_RELEASE", "Valid signature token received. Lock released.")
            conn.Write([]byte("SUCCESS: LOCK_RELEASED_SYSTEM_READY\n"))
        } else {
            logrouter.Emit("SECURITY", "THREE_KEY_REJECT", "Invalid administrative signature key dropped.")
            conn.Write([]byte("ERROR: INVALID_SIGNATURE_TOKEN\n"))
        }
        return
    }

    // Route B: Process regular layout typing entries
    logrouter.Emit("KEYBOARD_INPUT", "TEXT_INGRESS", "Ingested typed input stream string from keyboard")

    vr, err := pfvs.VerifyQuantumResult(rawPayload, "KEYBOARD_STREAM")
    if err != nil || !vr.Valid {
        logrouter.Emit("SECURITY", "BLOCK", "Keyboard stream dropped due to validation violation")
        conn.Write([]byte("ERROR: CONSTITUTIONAL_VIOLATION\n"))
        return
    }

    packetrouter.Route("KEYBOARD-TX-100")

    words := strings.Fields(rawPayload)
    var predictions []string
    if len(words) > 0 {
        lastWord := strings.Trim(words[len(words)-1], ".,!?\"'")
        predictions = predictive.GetPredictions(lastWord)
    }

    SystemLatch.mu.Lock()
    alreadyReleased := SystemLatch.KeysAuthorized
    SystemLatch.mu.Unlock()

    // Pass down the current release authorization state straight to the agent pool
    effectiveHold := vr.RequiresKeys
    if alreadyReleased {
        effectiveHold = false
    }

    trinity.RouteToAgents("KEYBOARD-TX-100", vr.Capability, rawPayload, effectiveHold)

    statusStr := "SUCCESS: STATE_ACCEPTED"
    if effectiveHold {
        statusStr = "HOLD: AWAITING_THREE_KEY_SIGNATURE"
    }

    responseString := statusStr + " | PREDICTIONS: " + strings.Join(predictions, ",") + "\n"
    conn.Write([]byte(responseString))
}
