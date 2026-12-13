package workers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// ScheduledEvent is one run of a cron trigger of the Worker.
type ScheduledEvent struct {
	// Cron is the trigger's cron expression, as in wrangler.jsonc.
	Cron string
	// Time is the time the run was scheduled for.
	Time time.Time
}

var scheduleHandler func(context.Context, ScheduledEvent) error

// OnSchedule sends every cron trigger of the Worker to f. The triggers
// are the "crons" of "triggers" in wrangler.jsonc; e.Cron tells which one
// runs. An error or a panic in f makes the run fail. The context ends
// when the run ends. A program calls OnSchedule once: a second call
// panics.
func OnSchedule(f func(ctx context.Context, e ScheduledEvent) error) error {
	if f == nil {
		panic("workers: OnSchedule with a nil function")
	}
	if scheduleHandler != nil {
		panic("workers: OnSchedule called twice")
	}
	scheduleHandler = f
	if !inWorker {
		return ErrNotWorker
	}
	return nil
}

// runScheduled runs the handler of OnSchedule for event id. The record
// is the cron and the scheduled time in Unix milliseconds. The answer is
// status 200, or 500 with the error: then the host fails the run.
func runScheduled(id int32) {
	w := &responseWriter{id: id, h: http.Header{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancels.Lock()
	cancels.m[id] = cancel
	cancels.Unlock()
	fail := func(msg string) {
		w.h.Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, msg)
	}
	defer func() {
		cancels.Lock()
		delete(cancels.m, id)
		cancels.Unlock()
		cancel()
	}()
	defer func() {
		if p := recover(); p != nil {
			printPanic(p)
			if !w.started {
				fail("workers: panic in the scheduled handler: " + panicText(p))
			}
		}
		respEnd(id)
	}()
	rec, err := hostBytes(func(p *byte, n int32) int32 { return reqRecord(id, p, n) })
	if err != nil {
		panic(err)
	}
	e, err := decodeScheduled(rec)
	if err != nil {
		panic(err)
	}
	if scheduleHandler == nil {
		logLine("workers: a cron trigger ran, but the program did not call workers.OnSchedule\n")
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := scheduleHandler(ctx, e); err != nil {
		fail(err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
}

func decodeScheduled(rec []byte) (ScheduledEvent, error) {
	cron, rest, err := readString(rec)
	if err != nil {
		return ScheduledEvent{}, err
	}
	ms, _, err := readString(rest)
	if err != nil {
		return ScheduledEvent{}, err
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return ScheduledEvent{}, errors.New("workers: bad scheduled time " + strconv.Quote(ms))
	}
	return ScheduledEvent{Cron: cron, Time: time.UnixMilli(n)}, nil
}
