package v1

import (
	"testing"
	"time"
)

func TestStartOfUTCDay(t *testing.T) {
	x := time.Date(2026, 4, 15, 14, 30, 0, 0, time.UTC)
	d := startOfUTCDay(x)
	if d.Hour() != 0 || d.Day() != 15 {
		t.Fatal(d)
	}
}

func TestStartOfISOWeekUTC(t *testing.T) {
	// Wednesday 2026-04-15 -> week starts Monday 2026-04-13
	wed := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	mon := startOfISOWeekUTC(wed)
	want := time.Date(2026, 4, 13, 0, 0, 0, 0, time.UTC)
	if !mon.Equal(want) {
		t.Fatalf("got %v want %v", mon, want)
	}
}
