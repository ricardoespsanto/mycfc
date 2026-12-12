//go:build integration

package handlers

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Uses the existing disposable publication fixture, including a real
// non-owner web connection, reviewed publication and current reader floor.
func TestTrainingSelfReportPostgresOwnPublishedDistinctAndPeriod(t *testing.T) {
	f := newPublicationDomainFixture(t)
	publisher := PostgresStructuredTrainingStore{Pool: f.web}
	if _, err := publisher.ConfirmPublication(t.Context(), f.review(t, "Self report future")); err != nil {
		t.Fatal(err)
	}
	store := PostgresTrainingSelfReportStore{Pool: f.web}
	rows, err := store.List(t.Context(), f.subject)
	if err != nil || len(rows) != 1 || rows[0].SessionID != f.session || rows[0].Intention != "" || rows[0].Actual != "" {
		t.Fatalf("own published rows: %+v %v", rows, err)
	}
	if _, err = store.List(t.Context(), f.actor); err != nil {
		t.Fatal(err)
	} // admin has no athlete write inheritance
	if err = store.Set(t.Context(), f.actor, f.session, "INTENTION", "GOING", 0); !errors.Is(err, errSelfReportScope) {
		t.Fatalf("admin forged athlete write: %v", err)
	}
	if err = store.Set(t.Context(), f.subject, uuid.New(), "INTENTION", "GOING", 0); !errors.Is(err, errSelfReportScope) {
		t.Fatalf("foreign session: %v", err)
	}
	if err = store.Set(t.Context(), f.subject, f.session, "ACTUAL", "ATTENDED", 0); !errors.Is(err, errSelfReportPhase) {
		t.Fatalf("future actual accepted: %v", err)
	}
	for _, v := range []struct {
		state   string
		version int64
	}{{"GOING", 0}, {"GOING", 0}, {"NOT_GOING", 1}, {"", 2}} {
		if err = store.Set(t.Context(), f.subject, f.session, "INTENTION", v.state, v.version); err != nil {
			t.Fatalf("intention %q: %v", v.state, err)
		}
	}
	if err = store.Set(t.Context(), f.subject, f.session, "INTENTION", "GOING", 1); !errors.Is(err, errSelfReportStale) {
		t.Fatalf("stale intent overwrite: %v", err)
	}
	rows, err = store.List(t.Context(), f.subject)
	if err != nil || len(rows) != 1 || rows[0].Intention != "" || rows[0].IntentionVersion != 3 || rows[0].ActualVersion != 0 {
		t.Fatalf("clear/unknown independence: %+v %v", rows, err)
	}
	var events int
	if err = f.web.QueryRow(t.Context(), `SELECT count(*) FROM training_session_self_report_events WHERE session_id=$1`, f.session).Scan(&events); err != nil || events != 3 {
		t.Fatalf("effective event count=%d %v", events, err)
	}

	// A second, already elapsed published plan for the same date-effective member.
	pastPlan, pastSession := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO training_plans(id,title,programme_id,training_group_id,season_id,week_start,created_by_id) VALUES($1,'Self report elapsed week',$2,$3,$4,date_trunc('week',CURRENT_DATE)::date,$5)`, pastPlan, f.programme, f.group, f.season, f.actor)
	f.exec(t, `INSERT INTO training_sessions(id,plan_id,title,starts_at,ends_at,created_by_id) VALUES($1,$2,'Self report elapsed session',(CURRENT_DATE::timestamp AT TIME ZONE 'Europe/Lisbon'),(CURRENT_DATE::timestamp AT TIME ZONE 'Europe/Lisbon')+interval '1 minute',$3)`, pastSession, pastPlan, f.actor)
	oldPlan, oldSession := f.plan, f.session
	f.plan, f.session = pastPlan, pastSession
	if _, err = publisher.ConfirmPublication(t.Context(), f.review(t, "Self report elapsed")); err != nil {
		t.Fatal(err)
	}
	f.plan, f.session = oldPlan, oldSession
	if err = store.Set(t.Context(), f.subject, pastSession, "INTENTION", "GOING", 0); !errors.Is(err, errSelfReportPhase) {
		t.Fatalf("elapsed intention accepted: %v", err)
	}
	if err = store.Set(t.Context(), f.subject, pastSession, "ACTUAL", "ATTENDED", 0); err != nil {
		t.Fatal(err)
	}
	if err = store.Set(t.Context(), f.subject, pastSession, "ACTUAL", "NOT_ATTENDED", 1); err != nil {
		t.Fatal(err)
	}
	if err = store.Set(t.Context(), f.subject, pastSession, "ACTUAL", "", 2); err != nil {
		t.Fatal(err)
	}
	if err = store.Set(t.Context(), f.subject, pastSession, "ACTUAL", "ATTENDED", 3); err != nil {
		t.Fatal(err)
	}
	rows, err = store.List(t.Context(), f.subject)
	if err != nil || len(rows) != 2 {
		t.Fatalf("two published rows: %+v %v", rows, err)
	}
	for _, row := range rows {
		if row.SessionID == pastSession && (row.Actual != "ATTENDED" || row.Intention != "") {
			t.Fatalf("actual independent from intention: %+v", row)
		}
	}
	period := PostgresTrainingAttendancePeriodStore{Pool: f.web}
	month := time.Now().In(lisbonLocation())
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, lisbonLocation())
	end := first.AddDate(0, 1, 0)
	// A platform administrator can manage placements, but cannot read this
	// coach-only summary without a current matching COACH grant. Even its
	// group name must not be returned by a rejected header lookup.
	if denied, err := period.List(t.Context(), f.actor, f.group, first, end); !errors.Is(err, errAttendanceScope) || denied.Group != "" || len(denied.Rows) != 0 {
		t.Fatalf("administrator-only period exposed coach data: %+v %v", denied, err)
	}
	coachID := uuid.New()
	f.exec(t, `INSERT INTO users(id,name,email,password_hash,date_of_birth) VALUES($1,'Scoped period coach',$2,'hash','1980-01-01')`, coachID, coachID.String()+"@example.test")
	f.exec(t, `INSERT INTO staff_grants(user_id,capability,programme_id,granted_by_id) VALUES($1,'COACH',$2,$3)`, coachID, f.programme, f.actor)
	var otherProgramme uuid.UUID
	if err = f.web.QueryRow(t.Context(), `SELECT id FROM public.programmes WHERE id<>$1 ORDER BY id LIMIT 1`, f.programme).Scan(&otherProgramme); err != nil {
		t.Fatal(err)
	}
	otherGroup := uuid.New()
	f.exec(t, `INSERT INTO training_groups(id,name,programme_id,created_by_id) VALUES($1,'Private other group',$2,$3)`, otherGroup, otherProgramme, f.actor)
	if denied, err := period.List(t.Context(), coachID, otherGroup, first, end); !errors.Is(err, errAttendanceScope) || denied.Group != "" || len(denied.Rows) != 0 {
		t.Fatalf("wrong-group coach exposed summary/header: %+v %v", denied, err)
	}
	report, err := period.List(t.Context(), coachID, f.group, first, end)
	if err != nil || len(report.Rows) != 1 || report.Rows[0].CoachState != "UNMARKED" || report.Rows[0].SelfState != "ATTENDED" {
		t.Fatalf("separate provenance period: %+v %v", report, err)
	}
	f.exec(t, `INSERT INTO staff_grants(user_id,capability,programme_id,granted_by_id) VALUES($1,'COACH',$2,$1)`, f.actor, f.programme)
	if report, err = period.List(t.Context(), f.actor, f.group, first, end); err != nil || len(report.Rows) != 1 {
		t.Fatalf("administrator with matching coach grant denied: %+v %v", report, err)
	}
	coach := PostgresTrainingAttendanceStore{Pool: f.web}
	if err = coach.Set(t.Context(), f.actor, pastSession, f.membership, "ABSENT", 0); err != nil {
		t.Fatal(err)
	}
	report, err = period.List(t.Context(), f.actor, f.group, first, first.AddDate(0, 1, 0))
	if err != nil || len(report.Rows) != 1 || report.Rows[0].CoachState != "ABSENT" || report.Rows[0].SelfState != "ATTENDED" {
		t.Fatalf("coach correction overwrote self report: %+v %v", report, err)
	}
	f.exec(t, `UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic period scope revoke' WHERE user_id IN ($1,$2) AND capability='COACH' AND revoked_at IS NULL`, f.actor, coachID)
	for _, principal := range []uuid.UUID{coachID, f.actor} {
		if denied, err := period.List(t.Context(), principal, f.group, first, end); !errors.Is(err, errAttendanceScope) || denied.Group != "" || len(denied.Rows) != 0 {
			t.Fatalf("revoked coach or administrator exposed summary/header: %+v %v", denied, err)
		}
	}
	if _, err = period.List(t.Context(), f.subject, f.group, first, first.AddDate(0, 1, 0)); !errors.Is(err, errAttendanceScope) {
		t.Fatalf("athlete accessed coach report: %v", err)
	}
	if err = store.Set(t.Context(), f.subject, pastSession, "ACTUAL", "NOT_ATTENDED", 4); err != nil {
		t.Fatal(err)
	}
	roster, err := coach.List(t.Context(), f.actor, pastSession)
	if err != nil || len(roster) != 1 || roster[0].State != "ABSENT" {
		t.Fatalf("self report overwrote audited coach record: %+v %v", roster, err)
	}
	f.exec(t, `UPDATE users SET is_active=false WHERE id=$1`, f.subject)
	if err = store.Set(t.Context(), f.subject, pastSession, "ACTUAL", "ATTENDED", 5); !errors.Is(err, errSelfReportScope) {
		t.Fatalf("revoked athlete wrote after deactivation: %v", err)
	}
}
