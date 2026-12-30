//go:build !windows

package main

import "time"

func humble() {}

func cpuSpent() time.Duration { return 0 }

func freeBytes(string) (int64, bool) { return 0, false }
