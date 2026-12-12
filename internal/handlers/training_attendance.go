package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	errAttendanceScope = errors.New("attendance scope or roster unavailable")
	errAttendanceStale = errors.New("attendance version changed")
)

type TrainingAttendanceRow struct {
	MembershipID uuid.UUID
	Name         string
	State        string
	Version      int64
}

type TrainingAttendanceStore interface {
	List(context.Context, uuid.UUID, uuid.UUID) ([]TrainingAttendanceRow, error)
	Set(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, int64) error
}

type PostgresTrainingAttendanceStore struct{ Pool *pgxpool.Pool }

// Always derive the roster from date-effective placements and membership, not
// from publication recipients, an RSVP or a historical attendance row.
const attendanceRoster = `
 SELECT membership.id,subject.name,coalesce(attendance.state,'UNMARKED'),coalesce(attendance.version,0)
 FROM public.training_sessions session
 JOIN public.training_plans plan ON plan.id=session.plan_id
 JOIN public.training_group_placements placement ON placement.group_id=plan.training_group_id
 JOIN public.users subject ON subject.id=placement.subject_user_id AND subject.is_active AND subject.erased_at IS NULL
 CROSS JOIN LATERAL public.training_placement_resolve(subject.id,plan.training_group_id,plan.season_id,public.training_session_local_date(session.scheduled_on,session.starts_at)) resolved
 JOIN public.user_memberships membership ON membership.id=resolved.membership_id AND resolved.placement_id=placement.id
 LEFT JOIN public.training_session_attendance attendance ON attendance.session_id=session.id AND attendance.membership_id=membership.id
 WHERE session.id=$1 AND public.training_placement_actor_scope($2,plan.training_group_id)
 AND (NOT subject.is_dependent OR EXISTS(SELECT 1 FROM public.guardian_authority_relationships relationship WHERE relationship.subject_user_id=subject.id AND public.guardian_authority_current(relationship.guardian_user_id,subject.id)))
 ORDER BY subject.name,membership.id`

func (s PostgresTrainingAttendanceStore) List(ctx context.Context, actor, session uuid.UUID) ([]TrainingAttendanceRow, error) {
	rows, err := s.Pool.Query(ctx, attendanceRoster, session, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrainingAttendanceRow, 0)
	for rows.Next() {
		var item TrainingAttendanceRow
		if err = rows.Scan(&item.MembershipID, &item.Name, &item.State, &item.Version); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// Serialize writes against session edits, actor grant changes and placement
// changes. The row version is the form's optimistic precondition. A replay of
// the already committed desired state is a no-op; a different stale request
// cannot overwrite a concurrent correction.
func (s PostgresTrainingAttendanceStore) Set(ctx context.Context, actor, sessionID, membershipID uuid.UUID, desired string, expected int64) error {
	if desired != "UNMARKED" && desired != "PRESENT" && desired != "ABSENT" || expected < 0 {
		return errAttendanceStale
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var group uuid.UUID
	var on time.Time
	var status string
	err = tx.QueryRow(ctx, `SELECT plan.training_group_id,public.training_session_local_date(session.scheduled_on,session.starts_at),session.status
 FROM public.training_sessions session JOIN public.training_plans plan ON plan.id=session.plan_id
 WHERE session.id=$1 AND plan.training_group_id IS NOT NULL FOR UPDATE OF session`, sessionID).Scan(&group, &on, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return errAttendanceScope
	}
	if err != nil {
		return err
	}
	if status != "ACTIVE" {
		return errAttendanceScope
	}
	// A revocation waits for these SHARE locks, and the scope is tested after
	// they are acquired. An already committed revocation wins before the test.
	_, err = tx.Exec(ctx, `SELECT id FROM public.users WHERE id=$1 FOR SHARE`, actor)
	if err != nil {
		return err
	}
	// Match placement-writer ordering: actor user, platform roles, staff
	// grants, then subject. A committed admin-role removal must win before
	// the scope recheck, even when the actor has no COACH grant.
	roles, err := tx.Query(ctx, `SELECT role_id FROM public.user_platform_roles WHERE user_id=$1 ORDER BY role_id FOR SHARE`, actor)
	if err != nil {
		return err
	}
	for roles.Next() {
	}
	err = roles.Err()
	roles.Close()
	if err != nil {
		return err
	}
	grants, err := tx.Query(ctx, `SELECT id FROM public.staff_grants WHERE user_id=$1 ORDER BY id FOR SHARE`, actor)
	if err != nil {
		return err
	}
	for grants.Next() {
	}
	err = grants.Err()
	grants.Close()
	if err != nil {
		return err
	}
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT public.training_placement_actor_scope($1,$2)`, actor, group).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return errAttendanceScope
	}
	var subject uuid.UUID
	err = tx.QueryRow(ctx, `SELECT user_id FROM public.user_memberships WHERE id=$1 FOR SHARE`, membershipID).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return errAttendanceScope
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `SELECT id FROM public.users WHERE id=$1 FOR SHARE`, subject)
	if err != nil {
		return err
	}
	// Resolve exactly the requested membership after the subject lock; no
	// arbitrary membership or a once-eligible athlete can enter this ledger.
	err = tx.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM public.training_plans plan JOIN public.training_group_placements placement ON placement.group_id=plan.training_group_id AND placement.subject_user_id=$3
 JOIN public.users subject ON subject.id=$3 AND subject.is_active AND subject.erased_at IS NULL
 CROSS JOIN LATERAL public.training_placement_resolve(subject.id,plan.training_group_id,plan.season_id,$4::date) resolved
 WHERE plan.id=(SELECT plan_id FROM public.training_sessions WHERE id=$1) AND plan.training_group_id=$2 AND resolved.membership_id=$5 AND resolved.placement_id=placement.id
 AND (NOT subject.is_dependent OR EXISTS(SELECT 1 FROM public.guardian_authority_relationships relationship WHERE relationship.subject_user_id=subject.id AND public.guardian_authority_current(relationship.guardian_user_id,subject.id))))`, sessionID, group, subject, on, membershipID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return errAttendanceScope
	}
	var prior string
	var version int64
	err = tx.QueryRow(ctx, `SELECT state,version FROM public.training_session_attendance WHERE session_id=$1 AND membership_id=$2 FOR UPDATE`, sessionID, membershipID).Scan(&prior, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		prior = "UNMARKED"
		version = 0
	} else if err != nil {
		return err
	}
	if prior == desired {
		return tx.Commit(ctx)
	}
	if expected != version {
		return errAttendanceStale
	}
	next := version + 1
	_, err = tx.Exec(ctx, `INSERT INTO public.training_session_attendance(session_id,membership_id,state,version,updated_by_id)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT(session_id,membership_id) DO UPDATE SET state=excluded.state,version=excluded.version,updated_by_id=excluded.updated_by_id,updated_at=clock_timestamp()`, sessionID, membershipID, desired, next, actor)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.training_session_attendance_events(session_id,membership_id,group_id,session_on,from_state,to_state,version,actor_user_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, sessionID, membershipID, group, on, prior, desired, next, actor)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h StructuredTraining) SaveCoachAttendance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	if !ok || h.Attendance == nil {
		h.System.NotFound(w, r)
		return
	}
	session, err := uuid.Parse(r.PathValue("id"))
	if err != nil || session.String() != r.PathValue("id") {
		h.System.NotFound(w, r)
		return
	}
	if err = r.ParseForm(); err != nil {
		http.Error(w, "Pedido inválido", http.StatusBadRequest)
		return
	}
	membership, err := uuid.Parse(r.FormValue("membership_id"))
	if err != nil || membership.String() != r.FormValue("membership_id") {
		http.Error(w, "Pedido inválido", http.StatusBadRequest)
		return
	}
	version, err := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if err != nil || version < 0 {
		http.Error(w, "Pedido inválido", http.StatusBadRequest)
		return
	}
	desired := strings.TrimSpace(r.FormValue("state"))
	if desired != "UNMARKED" && desired != "PRESENT" && desired != "ABSENT" {
		http.Error(w, "Estado inválido", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), trainingQueryTimeout)
	defer cancel()
	err = h.Attendance.Set(ctx, user.ID, session, membership, desired, version)
	if errors.Is(err, errAttendanceScope) {
		h.System.NotFound(w, r)
		return
	}
	if errors.Is(err, errAttendanceStale) {
		target, parseErr := url.Parse(coachAttendanceURL(session.String(), structuredPlannerReturn(r.FormValue("return_to"))))
		if parseErr != nil {
			h.System.InternalError(w, r)
			return
		}
		query := target.Query()
		query.Set("attendance_error", "stale")
		target.RawQuery = query.Encode()
		http.Redirect(w, r, target.String()+"#presencas", http.StatusSeeOther)
		return
	}
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	target := coachAttendanceURL(session.String(), structuredPlannerReturn(r.FormValue("return_to")))
	http.Redirect(w, r, fmt.Sprintf("%s#presencas", target), http.StatusSeeOther)
}
