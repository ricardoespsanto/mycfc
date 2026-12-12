package handlers

import (
	"github.com/cfcoimbra/mycfc/ui/pages"
	"testing"
	"time"
)

func TestCoachDoneClockPrecisionAndCancellation(t *testing.T) {
	end := time.Date(2026, 11, 13, 11, 0, 0, 0, time.UTC)
	start := end.Add(-time.Hour)
	lisbon := lisbonLocation()
	cases := []struct {
		name, precision, date, status string
		start, end                    *time.Time
		now                           time.Time
		want                          bool
	}{
		{"interval before end", "INTERVAL", "2026-11-13", "ACTIVE", &start, &end, end.Add(-time.Nanosecond), false},
		{"interval at end", "INTERVAL", "2026-11-13", "ACTIVE", &start, &end, end, false},
		{"interval after end", "INTERVAL", "2026-11-13", "ACTIVE", &start, &end, end.Add(time.Nanosecond), true},
		{"start only before", "START_ONLY", "2026-11-13", "ACTIVE", &start, nil, start.Add(-time.Nanosecond), false},
		{"start only at", "START_ONLY", "2026-11-13", "ACTIVE", &start, nil, start, false},
		{"start only after", "START_ONLY", "2026-11-13", "ACTIVE", &start, nil, start.Add(time.Nanosecond), true},
		{"spring DST date before Lisbon midnight", "DAY", "2026-03-29", "ACTIVE", nil, nil, time.Date(2026, 3, 30, 0, 0, 0, 0, lisbon).Add(-time.Nanosecond), false},
		{"spring DST date after Lisbon midnight", "DAY", "2026-03-29", "ACTIVE", nil, nil, time.Date(2026, 3, 30, 0, 0, 0, 0, lisbon), true},
		{"fall DST band before Lisbon midnight", "BAND", "2026-10-25", "ACTIVE", nil, nil, time.Date(2026, 10, 26, 0, 0, 0, 0, lisbon).Add(-time.Nanosecond), false},
		{"fall DST band after Lisbon midnight", "BAND", "2026-10-25", "ACTIVE", nil, nil, time.Date(2026, 10, 26, 0, 0, 0, 0, lisbon), true},
		{"UTC clock is not Lisbon midnight", "DAY", "2026-03-29", "ACTIVE", nil, nil, time.Date(2026, 3, 29, 23, 0, 0, 0, time.UTC).Add(-time.Nanosecond), false},
		{"cancelled after end", "INTERVAL", "2026-11-13", "CANCELLED", &start, &end, end.Add(time.Hour), false},
		{"invalid date", "DAY", "invalid", "ACTIVE", nil, nil, end.Add(time.Hour), false},
		{"unknown precision", "UNKNOWN", "2026-11-13", "ACTIVE", nil, nil, end.Add(time.Hour), false},
		{"interval missing end falls back to start", "INTERVAL", "2026-11-13", "ACTIVE", &start, nil, end.Add(time.Hour), true},
		{"unknown time", "INTERVAL", "2026-11-13", "ACTIVE", nil, nil, end.Add(time.Hour), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := coachSessionDone(tc.precision, tc.date, tc.status, tc.start, tc.end, tc.now); got != tc.want {
				t.Fatalf("Done=%t want %t", got, tc.want)
			}
		})
	}
	session := pages.StructuredTrainingSession{StartsOn: "2026-11-13", Status: "ACTIVE", StartInstant: start, EndInstant: end, Schedule: pages.TrainingScheduleView{Known: true, Precision: "INTERVAL"}}
	if !coachSessionDoneView(session, end.Add(time.Second)) {
		t.Fatal("detail/week view lost instant")
	}
	session.Schedule.Unavailable = true
	if coachSessionDoneView(session, end.Add(time.Second)) {
		t.Fatal("unavailable schedule inferred Done")
	}
}
