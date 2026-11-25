package encryption

import "fmt"

// Encrypt is a placeholder: it returns the input bytes unmodified and performs
// no confidentiality, integrity or key management. It is deliberately loud
// because a function called Encrypt that passes data through would otherwise
// invite callers to treat plaintext as protected.
//
// Nothing in COS currently stores user-supplied API keys; when that feature is
// built it must use real AES-GCM (see crypto/aes + crypto/cipher) with a key
// from the environment or a KMS, never this function.
func Encrypt(data []byte) []byte {
    fmt.Printf("EncryptionPlane: WARNING no cryptography applied, %d bytes pass through in plaintext\n", len(data))
    return data
}
