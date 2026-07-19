package ioplane

import "fmt"

func Signal(device string, msg string) {
    fmt.Printf("IOPlane: %s -> %s\n", device, msg)
}
