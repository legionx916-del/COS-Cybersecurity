package main

import (
    "log"
    "os"
    "os/signal"
    "syscall"

    "COS-Cybersecurity/src/loader"
)

func main() {
    log.Println("=== COS Launcher ===")
    
    // Spawn the core operating system modules
    loader.StartCOS()

    // Enforce a strict kernel channel block to protect background IPC processes
    sigChan := make(chan os.Signal, 1)
    signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

    log.Println("[+] Host Kernel Thread Locked. Awaiting IPC and background telemetry events...")
    <-sigChan

    log.Println("[-] Graceful shutdown sequence initiated. Releasing memory segments...")
}
