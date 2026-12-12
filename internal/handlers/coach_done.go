package handlers

import (
	"github.com/cfcoimbra/mycfc/ui/pages"
	"time"
)

func coachSessionDoneView(session pages.StructuredTrainingSession, now time.Time) bool {
	if session.Schedule.Unavailable || !session.Schedule.Known {
		return false
	}
	var start, end *time.Time
	if !session.StartInstant.IsZero() {
		start = &session.StartInstant
	}
	if !session.EndInstant.IsZero() {
		end = &session.EndInstant
	}
	return coachSessionDone(session.Schedule.Precision, session.StartsOn, session.Status, start, end, now)
}

// coachSessionDone is display-only. It never mutates lifecycle, attendance,
// publication or athlete outcomes. Unknown/invalid schedules do not imply Done.
func coachSessionDone(precision, date, status string, start, end *time.Time, now time.Time) bool {
	if status == "CANCELLED" || now.IsZero() {
		return false
	}
	switch TrainingSchedulePrecision(precision) {
	case TrainingScheduleInterval, TrainingScheduleStartOnly:
		if end != nil && !end.IsZero() {
			return now.After(*end)
		}
		return start != nil && !start.IsZero() && now.After(*start)
	case TrainingScheduleDay, TrainingScheduleBand:
		if !validWorkspaceDate(date) {
			return false
		}
		day, err := time.ParseInLocation("2006-01-02", date, lisbonLocation())
		return err == nil && !now.Before(day.AddDate(0, 0, 1))
	default:
		return false
	}
}
