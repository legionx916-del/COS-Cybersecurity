package encryption

import "fmt"

func Encrypt(data []byte) []byte {
    fmt.Printf("EncryptionPlane: encrypting %d bytes\n", len(data))
    return data
}
