package snapshot

import (
    "fmt"
    "os"
    "time"
)

func Save(label string, data string) error {
    path := os.ExpandEnv("$HOME/COS-Cybersecurity/snapshots")
    os.MkdirAll(path, 0755)

    file := fmt.Sprintf("%s/%s-%s.snap",
        path,
        label,
        time.Now().UTC().Format("20060102T150405"),
    )

    return os.WriteFile(file, []byte(data), 0644)
}
