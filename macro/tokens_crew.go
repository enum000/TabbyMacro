package main

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// crew — потоки, на которых думает нейросеть. У Windows они просят меньше внимания, чем игра:
// когда процессора не хватает на всех, первой его получает игра, а не макрос.
type crew struct {
	size int
	jobs chan func()
}

func newCrew(size int) *crew {
	c := &crew{size, make(chan func(), size)}
	for range size {
		go func() {
			runtime.LockOSThread()
			humble()
			for job := range c.jobs {
				job()
			}
		}()
	}
	return c
}

// each раздаёт строки кусками по step: кто освободился, тот берёт следующий.
func (c *crew) each(rows, step int, work func(from, to int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(c.size, (rows+step-1)/step) {
		wg.Add(1)
		c.jobs <- func() {
			defer wg.Done()
			for {
				to := int(next.Add(int64(step)))
				if to-step >= rows {
					return
				}
				work(to-step, min(rows, to))
			}
		}
	}
	wg.Wait()
}
