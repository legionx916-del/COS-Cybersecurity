package memoryplane

import "fmt"

func Allocate(bytes int) {
    fmt.Printf("MemoryPlane: allocating %d bytes\n", bytes)
}
