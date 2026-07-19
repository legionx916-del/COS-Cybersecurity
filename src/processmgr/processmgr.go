package processmgr

import "fmt"

type Process struct {
    ID   string
    Name string
}

func Start(p Process) {
    fmt.Printf("ProcessMgr: starting %s (%s)\n", p.Name, p.ID)
}
