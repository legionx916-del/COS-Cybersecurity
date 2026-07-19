package storageplane

import "fmt"

func Write(path string, data []byte) {
    fmt.Printf("StoragePlane: write to %s (%d bytes)\n", path, len(data))
}
