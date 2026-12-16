package scheduler

import (
	"testing"
	"time"
)

func TestCronAndTimezoneCalculations(t *testing.T) {
	base := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	// 09:30 Asia/Kolkata (UTC+05:30) is 04:00 UTC
	next, err := ComputeNextRun("cron", "30 9 * * *", 0, nil, "Asia/Kolkata", base)
	if err != nil {
		t.Fatalf("ComputeNextRun Asia/Kolkata: %v", err)
	}
	if next.Hour() != 4 || next.Minute() != 0 {
		t.Fatalf("expected 04:00 UTC for 09:30 Asia/Kolkata, got %s", next.Format(time.RFC3339))
	}

	preview, err := PreviewNextRuns("interval", "", 60, nil, "UTC", base, 3)
	if err != nil || len(preview) != 3 {
		t.Fatalf("expected 3 interval previews, got %d err=%v", len(preview), err)
	}
	if !preview[2].Equal(base.Add(3 * time.Minute)) {
		t.Fatalf("unexpected 3rd interval timestamp: %s", preview[2])
	}

	if _, err := ComputeNextRun("cron", "not-a-cron", 0, nil, "UTC", base); err == nil {
		t.Fatal("expected invalid cron expression to error")
	}
	if _, err := ComputeNextRun("interval", "", 5, nil, "UTC", base); err == nil {
		t.Fatal("expected interval < 10s to error")
	}
}
