//go:build integration

package handlers

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Opt-in TEST_DATABASE_URL; optional TEST_COACH_NOTE_RUNTIME_ROLE exercises a
// separately provisioned, non-owner role. Synthetic immutable records are
// retained only in the caller-owned disposable database.
func TestCoachNotePostgresPrivateScopedSaveAndRevocation(t *testing.T) {
	ctx := t.Context()
	owner := seasonTestPool(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := owner.Exec(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	var programme uuid.UUID
	if e := owner.QueryRow(ctx, `SELECT id FROM programmes WHERE code='Leisure'`).Scan(&programme); e != nil {
		t.Fatal(e)
	}
	admin, coach, other, revoked := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	season, group, plan, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for name, id := range map[string]uuid.UUID{"admin": admin, "coach": coach, "other": other, "revoked": revoked} {
		exec(`INSERT INTO users(id,name,email,password_hash,date_of_birth) VALUES($1,$2,$3,'hash','1990-01-01')`, id, "Coach note "+name, id.String()+"@example.test")
	}
	exec(`INSERT INTO user_platform_roles(user_id,role_id) SELECT $1,id FROM platform_roles WHERE code='ADMIN'`, admin)
	exec(`INSERT INTO seasons(id,code,name,starts_on,ends_on) VALUES($1,$2,'Coach note synthetic season','2026-10-01','2027-06-30')`, season, "N"+uuid.NewString()[:8])
	exec(`INSERT INTO training_groups(id,name,programme_id,created_by_id) VALUES($1,'Coach note synthetic group',$2,$3)`, group, programme, admin)
	for _, actor := range []uuid.UUID{coach, revoked} {
		exec(`INSERT INTO staff_grants(user_id,capability,programme_id,granted_by_id) VALUES($1,'COACH',$2,$3)`, actor, programme, admin)
	}
	exec(`UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic revoked' WHERE user_id=$2`, admin, revoked)
	exec(`INSERT INTO training_plans(id,title,programme_id,training_group_id,season_id,week_start,created_by_id) VALUES($1,'Coach note synthetic week',$2,$3,$4,'2026-11-09',$5)`, plan, programme, group, season, admin)
	exec(`INSERT INTO training_sessions(id,plan_id,title,starts_at,ends_at,created_by_id) VALUES($1,$2,'Coach note synthetic session','2026-11-12 10:00+00','2026-11-12 11:00+00',$3)`, session, plan, admin)
	runtime := owner
	if role := os.Getenv("TEST_COACH_NOTE_RUNTIME_ROLE"); role != "" {
		cfg, e := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
		if e != nil {
			t.Fatal(e)
		}
		cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, e := conn.Exec(ctx, "SET ROLE "+pgx.Identifier{role}.Sanitize())
			return e
		}
		runtime, e = pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(runtime.Close)
		var actual string
		if e = runtime.QueryRow(ctx, `SELECT current_user`).Scan(&actual); e != nil || actual != role {
			t.Fatalf("non-owner runtime role %q: %q %v", role, actual, e)
		}
		t.Logf("note store exercised as disposable non-owner role %q", role)
	} else {
		t.Log("non-owner role NOT RUN: TEST_COACH_NOTE_RUNTIME_ROLE unset")
	}
	store := PostgresCoachNoteStore{Pool: runtime}
	note, e := store.Read(ctx, coach, session)
	if e != nil || note.Text != "" || note.Version != 0 {
		t.Fatalf("empty private note: %+v %v", note, e)
	}
	if e = store.Save(ctx, coach, session, "", 0); e != nil {
		t.Fatal("empty retry: ", e)
	}
	if e = store.Save(ctx, coach, session, "  Nota privada do treino  ", 0); e != nil {
		t.Fatal("create: ", e)
	}
	if e = store.Save(ctx, coach, session, "Nota privada do treino", 0); e != nil {
		t.Fatal("duplicate: ", e)
	}
	note, e = store.Read(ctx, coach, session)
	if e != nil || note.Text != "Nota privada do treino" || note.Version != 1 {
		t.Fatalf("committed read/duplicate: %+v %v", note, e)
	}
	if e = store.Save(ctx, coach, session, "Nota concorrente", 0); !errors.Is(e, errCoachNoteStale) {
		t.Fatalf("stale changed note: %v", e)
	}
	if e = store.Save(ctx, coach, session, "Corrigida", 1); e != nil {
		t.Fatal("correction: ", e)
	}
	var actor uuid.UUID
	var version int64
	var saved string
	var updated time.Time
	if e = owner.QueryRow(ctx, `SELECT note,version,updated_by_id,updated_at FROM training_session_coach_notes WHERE session_id=$1`, session).Scan(&saved, &version, &actor, &updated); e != nil || saved != "Corrigida" || version != 2 || actor != coach || updated.IsZero() {
		t.Fatalf("stored actor/version: %q %d %s %v", saved, version, actor, e)
	}
	if e = store.Save(ctx, coach, session, "", 2); e != nil {
		t.Fatal("clear: ", e)
	}
	note, e = store.Read(ctx, coach, session)
	if e != nil || note.Text != "" || note.Version != 3 {
		t.Fatalf("clear retained: %+v %v", note, e)
	}
	for name, id := range map[string]uuid.UUID{"admin without coach": admin, "unscoped": other, "revoked coach": revoked} {
		if _, e = store.Read(ctx, id, session); !errors.Is(e, errCoachNoteScope) {
			t.Errorf("%s read: %v", name, e)
		}
		if e = store.Save(ctx, id, session, "foreign", 3); !errors.Is(e, errCoachNoteScope) {
			t.Errorf("%s write: %v", name, e)
		}
	}
	exec(`UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic post-write revoke' WHERE user_id=$2 AND revoked_at IS NULL`, admin, coach)
	if _, e = store.Read(ctx, coach, session); !errors.Is(e, errCoachNoteScope) {
		t.Fatalf("post-write revoked read: %v", e)
	}
	if e = store.Save(ctx, coach, session, "again", 3); !errors.Is(e, errCoachNoteScope) {
		t.Fatalf("post-write revoked write: %v", e)
	}
	var publications, prescriptions, outcomes, notes int
	var status string
	e = owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM training_plan_publications WHERE plan_id=$1),(SELECT count(*) FROM training_prescriptions WHERE session_id=$2),(SELECT count(*) FROM training_session_outcomes WHERE session_id=$2),(SELECT count(*) FROM training_session_coach_notes WHERE session_id=$2),(SELECT status FROM training_sessions WHERE id=$2)`, plan, session).Scan(&publications, &prescriptions, &outcomes, &notes, &status)
	if e != nil || publications != 0 || prescriptions != 0 || outcomes != 0 || notes != 1 || status != "ACTIVE" {
		t.Fatalf("privacy/lifecycle separation: %d/%d/%d/%d/%s %v", publications, prescriptions, outcomes, notes, status, e)
	}
	t.Log("disposable PostgreSQL note save/read, duplicate/stale, private scope/revocation and unchanged lifecycle/publication/outcomes PASS")
}
