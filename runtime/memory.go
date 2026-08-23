package runtime

import (
	"os"
	"strings"
)

const memFile = "data/memory.log"

func Save(x string) {
	f, _ := os.OpenFile(memFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	defer f.Close()
	f.WriteString(x + "\n")
}

func Load() []string {
	b, err := os.ReadFile(memFile)
	if err != nil {
		return []string{}
	}
	return strings.Split(string(b), "\n")
}
