package workers

import (
	"context"
	"testing"
	"time"
)

func TestDecodeScheduled(t *testing.T) {
	var rec []byte
	for _, s := range []string{"*/5 * * * *", "1765612800000"} {
		rec = appendString(rec, s)
	}
	e, err := decodeScheduled(rec)
	if err != nil {
		t.Fatal(err)
	}
	if e.Cron != "*/5 * * * *" || !e.Time.Equal(time.UnixMilli(1765612800000)) {
		t.Fatalf("got %+v", e)
	}
	if _, err := decodeScheduled(appendString(appendString(nil, "x"), "soon")); err == nil {
		t.Fatal("a bad time decodes")
	}
}

func TestOnScheduleTwicePanics(t *testing.T) {
	defer func() { scheduleHandler = nil }()
	f := func(context.Context, ScheduledEvent) error { return nil }
	OnSchedule(f)
	defer func() {
		if recover() == nil {
			t.Fatal("a second OnSchedule does not panic")
		}
	}()
	OnSchedule(f)
}
