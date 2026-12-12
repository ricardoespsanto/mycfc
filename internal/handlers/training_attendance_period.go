package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/cfcoimbra/mycfc/ui/components"
	"github.com/cfcoimbra/mycfc/ui/pages"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TrainingAttendancePeriodRow struct {
	AthleteID, MembershipID, SessionID      uuid.UUID
	Athlete, Session, CoachState, SelfState string
	On                                      time.Time
}
type TrainingAttendancePeriod struct {
	Group string
	Rows  []TrainingAttendancePeriodRow
}
type TrainingAttendancePeriodStore interface {
	List(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) (TrainingAttendancePeriod, error)
}
type PostgresTrainingAttendancePeriodStore struct{ Pool *pgxpool.Pool }

// One bounded civil month, current coach grant and date-effective eligible roster.
// Counts do not infer a missed session from a missing answer and do not edit
// either ledger. Time-derived Done is independent of the two response sources.
func (s PostgresTrainingAttendancePeriodStore) List(ctx context.Context, actor, group uuid.UUID, start, end time.Time) (TrainingAttendancePeriod, error) {
	var result TrainingAttendancePeriod
	err := s.Pool.QueryRow(ctx, `SELECT group_row.name FROM public.training_groups group_row
 WHERE group_row.id=$1 AND public.training_placement_actor_scope($2,group_row.id)
 AND EXISTS(SELECT 1 FROM public.staff_grants grant_row WHERE grant_row.user_id=$2
 AND grant_row.capability='COACH' AND grant_row.revoked_at IS NULL
 AND ((group_row.programme_id IS NOT NULL AND grant_row.programme_id=group_row.programme_id)
 OR (group_row.team_id IS NOT NULL AND grant_row.team_id=group_row.team_id)))`, group, actor).Scan(&result.Group)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, errAttendanceScope
	}
	if err != nil {
		return result, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT subject.id,membership.id,session.id,subject.name,session.title,
 public.training_session_local_date(session.scheduled_on,session.starts_at),
 coalesce(attendance.state,'UNMARKED'),coalesce(report.actual,'')
 FROM public.training_sessions session
 JOIN public.training_plans plan ON plan.id=session.plan_id AND plan.training_group_id=$2
 JOIN public.training_group_placements placement ON placement.group_id=$2
 JOIN public.users subject ON subject.id=placement.subject_user_id AND subject.is_active AND subject.erased_at IS NULL
 CROSS JOIN LATERAL public.training_placement_resolve(subject.id,$2,plan.season_id,public.training_session_local_date(session.scheduled_on,session.starts_at)) resolved
 JOIN public.user_memberships membership ON membership.id=resolved.membership_id AND resolved.placement_id=placement.id
 LEFT JOIN public.training_session_attendance attendance ON attendance.session_id=session.id AND attendance.membership_id=membership.id
 LEFT JOIN public.training_session_self_reports report ON report.session_id=session.id AND report.athlete_user_id=subject.id
 WHERE public.training_placement_actor_scope($1,$2) AND session.status='ACTIVE'
 AND EXISTS(SELECT 1 FROM public.staff_grants grant_row JOIN public.training_groups group_row ON group_row.id=$2
 WHERE grant_row.user_id=$1 AND grant_row.capability='COACH' AND grant_row.revoked_at IS NULL
 AND ((group_row.programme_id IS NOT NULL AND grant_row.programme_id=group_row.programme_id)
 OR (group_row.team_id IS NOT NULL AND grant_row.team_id=group_row.team_id)))
 AND (NOT subject.is_dependent OR EXISTS(SELECT 1 FROM public.guardian_authority_relationships relationship WHERE relationship.subject_user_id=subject.id AND public.guardian_authority_current(relationship.guardian_user_id,subject.id)))
 AND public.training_session_local_date(session.scheduled_on,session.starts_at)>=$3::date
 AND public.training_session_local_date(session.scheduled_on,session.starts_at)<$4::date
 AND CASE WHEN session.schedule_precision IN ('INTERVAL','START_ONLY') THEN clock_timestamp()>coalesce(session.ends_at,session.starts_at)
 WHEN session.schedule_precision IN ('DAY','BAND') THEN (clock_timestamp() AT TIME ZONE 'Europe/Lisbon')::date>public.training_session_local_date(session.scheduled_on,session.starts_at)
 ELSE false END
 ORDER BY subject.name,membership.id,public.training_session_local_date(session.scheduled_on,session.starts_at),session.id`, actor, group, start, end)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var row TrainingAttendancePeriodRow
		if err = rows.Scan(&row.AthleteID, &row.MembershipID, &row.SessionID, &row.Athlete, &row.Session, &row.On, &row.CoachState, &row.SelfState); err != nil {
			return result, err
		}
		result.Rows = append(result.Rows, row)
	}
	return result, rows.Err()
}

func (h StructuredTraining) CoachAttendancePeriod(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	if !ok || h.AttendancePeriod == nil {
		h.System.NotFound(w, r)
		return
	}
	group, err := uuid.Parse(r.URL.Query().Get("group_id"))
	if err != nil || group.String() != r.URL.Query().Get("group_id") {
		h.System.NotFound(w, r)
		return
	}
	month := r.URL.Query().Get("month")
	if month == "" {
		month = time.Now().In(h.location()).Format("2006-01")
	}
	start, err := time.ParseInLocation("2006-01", month, h.location())
	if err != nil || start.Format("2006-01") != month {
		http.Error(w, "Mês inválido", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), trainingQueryTimeout)
	defer cancel()
	period, err := h.AttendancePeriod.List(ctx, user.ID, group, start, start.AddDate(0, 1, 0))
	if errors.Is(err, errAttendanceScope) {
		h.System.NotFound(w, r)
		return
	}
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	page := pages.CoachAttendancePeriodPage{Meta: h.meta(r, user, true), GroupID: group.String(), Group: period.Group, Month: month}
	page.Meta.PageLabel = "Presenças do mês"
	page.Meta.Breadcrumbs = []components.NavigationItem{{Label: "Planeamento semanal", Path: "/admin/treinos/estruturados"}}
	athletes := map[uuid.UUID]*pages.CoachAttendancePeriodAthlete{}
	for _, row := range period.Rows {
		a := athletes[row.AthleteID]
		if a == nil {
			a = &pages.CoachAttendancePeriodAthlete{Name: row.Athlete}
			athletes[row.AthleteID] = a
		}
		a.Eligible++
		switch row.CoachState {
		case "PRESENT":
			a.CoachPresent++
		case "ABSENT":
			a.CoachAbsent++
		default:
			a.CoachUnknown++
		}
		switch row.SelfState {
		case "ATTENDED":
			a.SelfPresent++
		case "NOT_ATTENDED":
			a.SelfAbsent++
		default:
			a.SelfUnknown++
		}
		a.History = append(a.History, pages.CoachAttendancePeriodSession{Title: row.Session, On: row.On.Format("02/01"), Coach: row.CoachState, Self: row.SelfState, URL: coachAttendanceURL(row.SessionID.String(), "")})
	}
	for _, a := range athletes {
		page.Athletes = append(page.Athletes, *a)
	}
	least := r.URL.Query().Get("order") == "least"
	sort.Slice(page.Athletes, func(i, j int) bool {
		a, b := page.Athletes[i], page.Athletes[j]
		// Unanswered is unknown, not a zero-attendance observation.
		aAnswered := a.SelfPresent+a.SelfAbsent > 0
		bAnswered := b.SelfPresent+b.SelfAbsent > 0
		if aAnswered != bAnswered {
			return aAnswered
		}
		if a.SelfPresent != b.SelfPresent {
			if least {
				return a.SelfPresent < b.SelfPresent
			}
			return a.SelfPresent > b.SelfPresent
		}
		return a.Name < b.Name
	})
	page.Least = least
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.CoachAttendancePeriodScreen(page).Render(r.Context(), w)
}
func attendancePeriodURL(group, month, order string) string {
	v := url.Values{"group_id": {group}, "month": {month}}
	if order != "" {
		v.Set("order", order)
	}
	return "/admin/treinos/estruturados/presencas?" + v.Encode()
}
