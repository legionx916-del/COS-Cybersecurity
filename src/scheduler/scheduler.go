package scheduler

import (
    "fmt"
    "sync"
    "time"

    "COS-Cybersecurity/src/handlers"
)

type Job struct {
    EventID string
}

type Scheduler struct {
    queue chan Job
    wg    sync.WaitGroup
}

func NewScheduler(size int) *Scheduler {
    return &Scheduler{
        queue: make(chan Job, size),
    }
}

func (s *Scheduler) Start(workers int) {
    for i := 0; i < workers; i++ {
        go func(id int) {
            for job := range s.queue {
                fmt.Printf("Worker %d running job %s\n", id, job.EventID)
                handlers.RunQuantumPipeline(job.EventID)
                time.Sleep(10 * time.Millisecond)
                s.wg.Done()
            }
        }(i)
    }
}

func (s *Scheduler) Submit(eventID string) {
    s.wg.Add(1)
    s.queue <- Job{EventID: eventID}
}

func (s *Scheduler) Wait() {
    s.wg.Wait()
}
