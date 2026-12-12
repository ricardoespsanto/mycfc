package handlers

import (
	"context"
	"errors"
	"net/http"

	"strconv"
	"strings"
	"time"

	csrf "filippo.io/csrf/gorilla"
	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/ui/components"
	"github.com/cfcoimbra/mycfc/ui/pages"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errSelfReportScope = errors.New("own published session unavailable")
var errSelfReportStale = errors.New("self-report version changed")
var errSelfReportPhase = errors.New("self-report phase unavailable")

type TrainingSelfReportRow struct {
	SessionID, MembershipID                     uuid.UUID
	Title, Precision, Status, Intention, Actual string
	On                                          time.Time
	Start, End                                  *time.Time
	IntentionVersion, ActualVersion             int64
}
type TrainingSelfReportStore interface {
	List(context.Context, uuid.UUID) ([]TrainingSelfReportRow, error)
	Set(context.Context, uuid.UUID, uuid.UUID, string, string, int64) error
}
type PostgresTrainingSelfReportStore struct{ Pool *pgxpool.Pool }

// Only the actor's latest currently delivered, date-eligible, published group
// prescription qualifies. A guardian may read a dependent's prescription, but
// never obtains the dependent's write identity here.
const selfReportScope = `FROM public.training_prescriptions prescription
 JOIN public.training_plan_publications publication ON publication.id=prescription.publication_id
 JOIN public.training_sessions session ON session.id=prescription.session_id
 JOIN public.training_plans plan ON plan.id=session.plan_id
 JOIN public.users subject ON subject.id=prescription.athlete_user_id AND subject.is_active AND subject.erased_at IS NULL
 CROSS JOIN LATERAL public.training_placement_resolve(subject.id,plan.training_group_id,plan.season_id,public.training_session_local_date(session.scheduled_on,session.starts_at)) resolved
 JOIN public.user_memberships membership ON membership.id=resolved.membership_id AND membership.id=prescription.membership_id
 LEFT JOIN public.training_session_self_reports report ON report.session_id=session.id AND report.athlete_user_id=$1
 WHERE prescription.athlete_user_id=$1 AND plan.training_group_id IS NOT NULL
 AND resolved.placement_id=prescription.placement_id
 AND public.training_prescription_current_delivery(prescription.id)
 AND publication.revision=(SELECT max(latest.revision) FROM public.training_plan_publications latest WHERE latest.plan_id=plan.id)
 AND EXISTS(SELECT 1 FROM public.user_memberships current_member WHERE current_member.user_id=$1
   AND current_member.id=prescription.membership_id AND current_member.season_id=plan.season_id AND current_member.starts_on<=(clock_timestamp() AT TIME ZONE 'Europe/Lisbon')::date
   AND (current_member.ends_on IS NULL OR current_member.ends_on>=(clock_timestamp() AT TIME ZONE 'Europe/Lisbon')::date))`

func (s PostgresTrainingSelfReportStore) List(ctx context.Context, actor uuid.UUID) ([]TrainingSelfReportRow, error) {
	rows, err := s.Pool.Query(ctx, `SELECT session.id,prescription.membership_id,session.title,session.schedule_precision,session.status,
 public.training_session_local_date(session.scheduled_on,session.starts_at),session.starts_at,session.ends_at,
 coalesce(report.intention,''),coalesce(report.actual,''),coalesce(report.intention_version,0),coalesce(report.actual_version,0)
 `+selfReportScope+`
 ORDER BY public.training_session_local_date(session.scheduled_on,session.starts_at) DESC,session.id DESC LIMIT 100`, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []TrainingSelfReportRow{}
	for rows.Next() {
		var r TrainingSelfReportRow
		if err = rows.Scan(&r.SessionID, &r.MembershipID, &r.Title, &r.Precision, &r.Status, &r.On, &r.Start, &r.End, &r.Intention, &r.Actual, &r.IntentionVersion, &r.ActualVersion); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// Phase is derived, never persisted. Unknown day/band clocks never invent an
// hour: before the Lisbon day intention is possible, after it actual is possible.
func selfReportPhase(r TrainingSelfReportRow, now time.Time) (intention, actual bool) {
	if r.Status != "ACTIVE" || now.IsZero() {
		return false, false
	}
	switch TrainingSchedulePrecision(r.Precision) {
	case TrainingScheduleInterval, TrainingScheduleStartOnly:
		if r.Start == nil || r.Start.IsZero() {
			return false, false
		}
		intention = now.Before(*r.Start)
		actual = coachSessionDone(r.Precision, r.On.Format("2006-01-02"), r.Status, r.Start, r.End, now)
	case TrainingScheduleDay, TrainingScheduleBand:
		day, err := time.ParseInLocation("2006-01-02", r.On.Format("2006-01-02"), lisbonLocation())
		if err != nil {
			return false, false
		}
		if day.IsZero() {
			return false, false
		}
		local := now.In(lisbonLocation())
		intention = local.Before(day)
		actual = !local.Before(day.AddDate(0, 0, 1))
	}
	return intention, actual
}

func selfReportWriteError(err error) error {
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && (pgerr.Code == "23505" || pgerr.Code == "40001") {
		return errSelfReportStale
	}
	return err
}

func (s PostgresTrainingSelfReportStore) Set(ctx context.Context, actor, sessionID uuid.UUID, kind, desired string, expected int64) error {
	if expected < 0 || (kind != "INTENTION" && kind != "ACTUAL") ||
		(kind == "INTENTION" && desired != "" && desired != "GOING" && desired != "NOT_GOING") ||
		(kind == "ACTUAL" && desired != "" && desired != "ATTENDED" && desired != "NOT_ATTENDED") {
		return errSelfReportStale
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize against schedule and cancellation edits, then revalidate current
	// subject, membership, placement and delivery after taking row locks.
	var r TrainingSelfReportRow
	var now time.Time
	err = tx.QueryRow(ctx, `SELECT session.id,session.title,session.schedule_precision,session.status,
 public.training_session_local_date(session.scheduled_on,session.starts_at),session.starts_at,session.ends_at,clock_timestamp()
 FROM public.training_sessions session WHERE session.id=$1 FOR UPDATE OF session`, sessionID).Scan(&r.SessionID, &r.Title, &r.Precision, &r.Status, &r.On, &r.Start, &r.End, &now)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSelfReportScope
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `SELECT id FROM public.users WHERE id=$1 FOR SHARE`, actor)
	if err != nil {
		return err
	}
	// Serializable predicate reads detect a competing roster/delivery change.
	// The hardened web role has SELECT, not UPDATE, on placement relations.
	var membership, placement uuid.UUID
	err = tx.QueryRow(ctx, `SELECT prescription.membership_id,prescription.placement_id `+selfReportScope+`
 AND session.id=$2`, actor, sessionID).Scan(&membership, &placement)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSelfReportScope
	}
	if err != nil {
		return err
	}
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+selfReportScope+` AND session.id=$2 AND prescription.membership_id=$3 AND prescription.placement_id=$4)`, actor, sessionID, membership, placement).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return errSelfReportScope
	}
	intention, actual := selfReportPhase(r, now)
	if kind == "INTENTION" && !intention || kind == "ACTUAL" && !actual {
		return errSelfReportPhase
	}
	var priorIntention, priorActual *string
	var intentionVersion, actualVersion int64
	err = tx.QueryRow(ctx, `SELECT intention,actual,intention_version,actual_version FROM public.training_session_self_reports WHERE session_id=$1 AND athlete_user_id=$2 FOR UPDATE`, sessionID, actor).Scan(&priorIntention, &priorActual, &intentionVersion, &actualVersion)
	existing := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		intentionVersion, actualVersion = 0, 0
	} else if err != nil {
		return selfReportWriteError(err)
	}
	prior := priorIntention
	version := intentionVersion
	if kind == "ACTUAL" {
		prior = priorActual
		version = actualVersion
	}
	from := "UNANSWERED"
	if prior != nil {
		from = *prior
	}
	to := desired
	if to == "" {
		to = "UNANSWERED"
	}
	if from == to {
		return selfReportWriteError(tx.Commit(ctx))
	} // duplicate desired state, not a correction
	if version != expected {
		return errSelfReportStale
	}
	if !existing {
		if kind == "INTENTION" {
			_, err = tx.Exec(ctx, `INSERT INTO public.training_session_self_reports(session_id,athlete_user_id,membership_id,intention,intention_version) VALUES($1,$2,$3,nullif($4,''),1)`, sessionID, actor, membership, desired)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO public.training_session_self_reports(session_id,athlete_user_id,membership_id,actual,actual_version) VALUES($1,$2,$3,nullif($4,''),1)`, sessionID, actor, membership, desired)
		}
	} else if kind == "INTENTION" {
		_, err = tx.Exec(ctx, `UPDATE public.training_session_self_reports SET intention=nullif($3,''),intention_version=intention_version+1,updated_at=clock_timestamp() WHERE session_id=$1 AND athlete_user_id=$2`, sessionID, actor, desired)
	} else {
		_, err = tx.Exec(ctx, `UPDATE public.training_session_self_reports SET actual=nullif($3,''),actual_version=actual_version+1,updated_at=clock_timestamp() WHERE session_id=$1 AND athlete_user_id=$2`, sessionID, actor, desired)
	}
	if err != nil {
		return selfReportWriteError(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.training_session_self_report_events(session_id,athlete_user_id,membership_id,kind,from_state,to_state,version) VALUES($1,$2,$3,$4,$5,$6,$7)`, sessionID, actor, membership, kind, from, to, version+1)
	if err != nil {
		return selfReportWriteError(err)
	}
	return selfReportWriteError(tx.Commit(ctx))
}

func selfReportURL() string { return "/treinos/presencas" }
func (h StructuredTraining) SelfReportsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	if !ok || h.SelfReports == nil {
		h.System.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), trainingQueryTimeout)
	defer cancel()
	rows, err := h.SelfReports.List(ctx, user.ID)
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	page := pages.AthleteSelfReportsPage{Meta: h.meta(r, user, false), CSRFField: templ.Raw(string(csrf.TemplateField(r)))}
	page.Meta.Title = "As minhas respostas aos treinos"
	page.Meta.PageLabel = "Respostas aos treinos"
	page.Meta.AreaLabel = "Atividade"
	page.Meta.Breadcrumbs = []components.NavigationItem{{Label: "Treinos", Path: "/treinos/estruturados"}}
	for _, row := range rows {
		before, after := selfReportPhase(row, time.Now())
		page.Sessions = append(page.Sessions, pages.AthleteSelfReportSession{ID: row.SessionID.String(), Title: row.Title, On: row.On.Format("02/01/2006"), Intention: row.Intention, Actual: row.Actual, IntentionVersion: row.IntentionVersion, ActualVersion: row.ActualVersion, CanIntend: before, CanReport: after})
	}
	if r.URL.Query().Get("error") == "stale" {
		page.Error = "A resposta foi alterada entretanto. Reveja os valores atuais antes de guardar."
	}
	if r.URL.Query().Get("error") == "phase" {
		page.Error = "Esta opção já não está disponível para a data e horário do treino. Reveja o estado atual."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.AthleteSelfReports(page).Render(r.Context(), w)
}
func (h StructuredTraining) SaveSelfReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	if !ok || h.SelfReports == nil {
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
	kind := strings.TrimSpace(r.FormValue("kind"))
	desired := r.FormValue("state")
	version, err := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if err != nil || version < 0 || (kind != "INTENTION" && kind != "ACTUAL") || (kind == "INTENTION" && desired != "" && desired != "GOING" && desired != "NOT_GOING") || (kind == "ACTUAL" && desired != "" && desired != "ATTENDED" && desired != "NOT_ATTENDED") {
		http.Error(w, "Pedido inválido", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), trainingQueryTimeout)
	defer cancel()
	err = h.SelfReports.Set(ctx, user.ID, session, kind, desired, version)
	if errors.Is(err, errSelfReportScope) {
		h.System.NotFound(w, r)
		return
	}
	if errors.Is(err, errSelfReportStale) {
		http.Redirect(w, r, selfReportURL()+"?error=stale#session-"+session.String(), http.StatusSeeOther)
		return
	}
	if errors.Is(err, errSelfReportPhase) {
		http.Redirect(w, r, selfReportURL()+"?error=phase#session-"+session.String(), http.StatusSeeOther)
		return
	}
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	http.Redirect(w, r, selfReportURL()+"#session-"+session.String(), http.StatusSeeOther)
}
