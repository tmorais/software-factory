package main

import (
	"github.com/tmorais/software-factory/internal/lander"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/queueview"
)

// wireQueue gives the real lander a queue tracker and returns it for the API (ADR-0015 queue
// view). The fake lander has no queue, so the API reports available:false; a nil interface (not a
// nil *Tracker) is returned in that case.
func wireQueue(land playbook.Lander) queueview.Reader {
	l, ok := land.(*lander.Lander)
	if !ok {
		return nil
	}
	l.Queue = queueview.NewTracker()
	return l.Queue
}
