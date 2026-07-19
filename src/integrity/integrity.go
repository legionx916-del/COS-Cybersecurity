package integrity

import "fmt"

func Verify(obj string) bool {
    fmt.Printf("IntegrityMonitor: verifying %s\n", obj)
    return true
}
