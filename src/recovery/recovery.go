package recovery

import (
    "fmt"
    "os"
)

func Restore(path string) (string, error) {
    data, err := os.ReadFile(path)
    if err != nil {
        return "", fmt.Errorf("recovery read error: %w", err)
    }

    return string(data), nil
}
