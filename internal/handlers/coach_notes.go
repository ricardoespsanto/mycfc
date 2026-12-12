package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errCoachNoteScope = errors.New("coach note scope unavailable")
var errCoachNoteStale = errors.New("coach note version changed")
var errCoachNoteInvalid = errors.New("coach note invalid")

type CoachNote struct {
	Text    string
	Version int64
}
type CoachNoteStore interface {
	Read(context.Context, uuid.UUID, uuid.UUID) (CoachNote, error)
	Save(context.Context, uuid.UUID, uuid.UUID, string, int64) error
}
type PostgresCoachNoteStore struct{ Pool *pgxpool.Pool }

// Only the currently scoped coach receives a note; no athlete, guardian or
// publication query selects this private table.
func (s PostgresCoachNoteStore) Read(ctx context.Context, actor, session uuid.UUID) (CoachNote, error) {
	var note CoachNote
	err := s.Pool.QueryRow(ctx, `SELECT coalesce(notes.note,''),coalesce(notes.version,0)
 FROM public.training_sessions session JOIN public.training_plans plan ON plan.id=session.plan_id
 LEFT JOIN public.training_session_coach_notes notes ON notes.session_id=session.id
 WHERE session.id=$1 AND plan.training_group_id IS NOT NULL AND public.training_placement_actor_scope($2,plan.training_group_id)
 AND EXISTS(SELECT 1 FROM public.training_groups grp JOIN public.staff_grants grant_row ON grant_row.user_id=$2 AND grant_row.capability='COACH' AND grant_row.revoked_at IS NULL
 AND ((grp.programme_id IS NOT NULL AND grant_row.programme_id=grp.programme_id) OR (grp.team_id IS NOT NULL AND grant_row.team_id=grp.team_id)) WHERE grp.id=plan.training_group_id)`, session, actor).Scan(&note.Text, &note.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return CoachNote{}, errCoachNoteScope
	}
	return note, err
}

// Desired-state, versioned save; an identical retry never increments version.
// Lock order mirrors the existing placement writer and #412 attendance writer.
func (s PostgresCoachNoteStore) Save(ctx context.Context, actor, session uuid.UUID, text string, expected int64) error {
	text = strings.TrimSpace(text)
	if expected < 0 || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 2000 {
		return errCoachNoteInvalid
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var group uuid.UUID
	err = tx.QueryRow(ctx, `SELECT plan.training_group_id FROM public.training_sessions session JOIN public.training_plans plan ON plan.id=session.plan_id WHERE session.id=$1 AND plan.training_group_id IS NOT NULL FOR UPDATE OF session`, session).Scan(&group)
	if errors.Is(err, pgx.ErrNoRows) {
		return errCoachNoteScope
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT id FROM public.users WHERE id=$1 FOR SHARE`, actor); err != nil {
		return err
	}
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
	if err = tx.QueryRow(ctx, `SELECT public.training_placement_actor_scope($1,$2) AND EXISTS(
 SELECT 1 FROM public.training_groups grp JOIN public.staff_grants grant_row ON grant_row.user_id=$1 AND grant_row.capability='COACH' AND grant_row.revoked_at IS NULL
 AND ((grp.programme_id IS NOT NULL AND grant_row.programme_id=grp.programme_id) OR (grp.team_id IS NOT NULL AND grant_row.team_id=grp.team_id)) WHERE grp.id=$2)`, actor, group).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return errCoachNoteScope
	}
	var old string
	var version int64
	err = tx.QueryRow(ctx, `SELECT note,version FROM public.training_session_coach_notes WHERE session_id=$1 FOR UPDATE`, session).Scan(&old, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		old = ""
		version = 0
	} else if err != nil {
		return err
	}
	if old == text {
		return tx.Commit(ctx)
	}
	if expected != version {
		return errCoachNoteStale
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.training_session_coach_notes(session_id,note,version,updated_by_id) VALUES($1,$2,$3,$4)
 ON CONFLICT(session_id) DO UPDATE SET note=excluded.note,version=excluded.version,updated_by_id=excluded.updated_by_id,updated_at=clock_timestamp()`, session, text, version+1, actor)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h StructuredTraining) SaveCoachNote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	if !ok || h.Notes == nil {
		h.System.NotFound(w, r)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id.String() != r.PathValue("id") {
		h.System.NotFound(w, r)
		return
	}
	if err = r.ParseForm(); err != nil {
		http.Error(w, "Pedido inválido", http.StatusBadRequest)
		return
	}
	version, err := strconv.ParseInt(r.FormValue("version"), 10, 64)
	if err != nil || version < 0 {
		http.Error(w, "Versão inválida", http.StatusBadRequest)
		return
	}
	text := r.FormValue("note")
	ctx, cancel := context.WithTimeout(r.Context(), trainingQueryTimeout)
	defer cancel()
	err = h.Notes.Save(ctx, user.ID, id, text, version)
	if errors.Is(err, errCoachNoteScope) {
		h.System.NotFound(w, r)
		return
	}
	if errors.Is(err, errCoachNoteInvalid) {
		http.Error(w, "Nota inválida: máximo de 2000 caracteres.", http.StatusUnprocessableEntity)
		return
	}
	target, parseErr := url.Parse(coachSessionURL(id.String(), structuredPlannerReturn(r.FormValue("return_to"))))
	if parseErr != nil {
		h.System.InternalError(w, r)
		return
	}
	if errors.Is(err, errCoachNoteStale) {
		q := target.Query()
		q.Set("coach_note_error", "stale")
		target.RawQuery = q.Encode()
		http.Redirect(w, r, target.String()+"#coach-notes", http.StatusSeeOther)
		return
	}
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	http.Redirect(w, r, target.String()+"#coach-notes", http.StatusSeeOther)
}
