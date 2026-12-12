//go:build integration

package handlers

import (
	"context"
	"errors"
	"os"
	"testing"

	dbgen "github.com/cfcoimbra/mycfc/internal/db/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCoachAnnouncementPostgresExactAudienceVisibilityAndReplay(t *testing.T) {
	ctx := t.Context()
	owner := seasonTestPool(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := owner.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	var programme uuid.UUID
	if e := owner.QueryRow(ctx, `SELECT id FROM programmes WHERE code='Leisure'`).Scan(&programme); e != nil {
		t.Fatal(e)
	}
	admin, coach, foreign, revoked, eligible, outsider, later := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	season, group, otherGroup, plan, session := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	membership, outsiderMembership, laterMembership := uuid.New(), uuid.New(), uuid.New()
	for label, id := range map[string]uuid.UUID{"admin": admin, "coach": coach, "foreign": foreign, "revoked": revoked, "eligible": eligible, "outsider": outsider, "later": later} {
		exec(`INSERT INTO users(id,name,email,password_hash,date_of_birth) VALUES($1,$2,$3,'hash','1990-01-01')`, id, "Session notice "+label, id.String()+"@example.test")
	}
	exec(`INSERT INTO user_platform_roles(user_id,role_id) SELECT $1,id FROM platform_roles WHERE code='ADMIN'`, admin)
	exec(`INSERT INTO seasons(id,code,name,starts_on,ends_on) VALUES($1,$2,'Session notice synthetic','2026-10-01','2027-06-30')`, season, "S"+uuid.NewString()[:8])
	exec(`INSERT INTO training_groups(id,name,programme_id,created_by_id) VALUES($1,'Session notice group',$2,$3),($4,'Outsider group',$2,$3)`, group, programme, admin, otherGroup)
	exec(`INSERT INTO staff_grants(user_id,capability,programme_id,granted_by_id) VALUES($1,'COACH',$2,$3),($4,'COACH',$2,$3)`, coach, programme, admin, revoked)
	exec(`UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic revoke' WHERE user_id=$2`, admin, revoked)
	for _, p := range []struct {
		user, membership, group uuid.UUID
		start                   string
	}{{eligible, membership, group, "2026-11-01"}, {outsider, outsiderMembership, otherGroup, "2026-11-01"}, {later, laterMembership, group, "2026-11-20"}} {
		exec(`INSERT INTO user_memberships(id,user_id,programme_id,season_id,starts_on) VALUES($1,$2,$3,$4,$5::date)`, p.membership, p.user, programme, season, p.start)
		change, placement := uuid.New(), uuid.New()
		tx, e := owner.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		_, e = tx.Exec(ctx, `INSERT INTO training_placement_changes(id,subject_user_id,programme_id,season_id,kind,destination_placement_id,effective_on,actor_user_id,canonical_command,head_revision) VALUES($1,$2,$3,$4,'JOIN',$5,$6::date,$7,'{}'::jsonb,1)`, change, p.user, programme, season, placement, p.start, admin)
		if e == nil {
			_, e = tx.Exec(ctx, `INSERT INTO training_group_placements(id,subject_user_id,programme_id,group_id,starts_on,change_id) VALUES($1,$2,$3,$4,$5::date,$6)`, placement, p.user, programme, p.group, p.start, change)
		}
		if e != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(e)
		}
		if e = tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO training_plans(id,title,programme_id,training_group_id,season_id,week_start,created_by_id) VALUES($1,'Session notice week',$2,$3,$4,'2026-11-09',$5)`, plan, programme, group, season, admin)
	exec(`INSERT INTO training_sessions(id,plan_id,title,starts_at,ends_at,created_by_id) VALUES($1,$2,'Session notice training','2026-11-12 10:00+00','2026-11-12 11:00+00',$3)`, session, plan, admin)
	runtime := owner
	if role := os.Getenv("TEST_COACH_ANNOUNCEMENT_RUNTIME_ROLE"); role != "" {
		cfg, e := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
		if e != nil {
			t.Fatal(e)
		}
		cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
			_, e := c.Exec(ctx, "SET ROLE "+pgx.Identifier{role}.Sanitize())
			return e
		}
		runtime, e = pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(runtime.Close)
		var current string
		if e = runtime.QueryRow(ctx, `SELECT current_user`).Scan(&current); e != nil || current != role {
			t.Fatalf("runtime role=%s err=%v", current, e)
		}
		t.Logf("non-owner runtime role %s", current)
	} else {
		t.Log("non-owner runtime NOT RUN")
	}
	store := PostgresCoachAnnouncementStore{Pool: runtime}
	q := dbgen.New(runtime)
	baselineUnread := map[uuid.UUID]int64{}
	for _, subject := range []uuid.UUID{eligible, outsider, later} {
		count, err := q.CountUnreadVisibleAnnouncements(ctx, subject)
		if err != nil {
			t.Fatal(err)
		}
		baselineUnread[subject] = count
	}
	a, e := store.Audience(ctx, coach, session)
	if e != nil || len(a.Recipients) != 1 || a.Recipients[0].UserID != eligible || a.Recipients[0].MembershipID != membership || a.GroupID != group || a.SessionOn != "2026-11-12" {
		t.Fatalf("exact date-eligible group: %+v %v", a, e)
	}
	for label, actor := range map[string]uuid.UUID{"unscoped": foreign, "revoked": revoked, "admin without coach": admin} {
		if _, e = store.Audience(ctx, actor, session); !errors.Is(e, errCoachAnnouncementScope) {
			t.Errorf("%s audience: %v", label, e)
		}
	}
	id := uuid.New()
	for label, actor := range map[string]uuid.UUID{"forged session": coach, "unscoped": foreign, "revoked": revoked} {
		target := session
		if label == "forged session" {
			target = uuid.New()
		}
		if _, e = store.Send(ctx, actor, target, uuid.New(), a.digest(), "Aviso treino", "Mensagem da sessão"); !errors.Is(e, errCoachAnnouncementScope) {
			t.Errorf("%s send: %v", label, e)
		}
	}
	if _, e = store.Send(ctx, coach, session, id, "wrong-hash", "Aviso treino", "Mensagem da sessão"); !errors.Is(e, errCoachAnnouncementChanged) {
		t.Fatalf("forged target digest: %v", e)
	}
	sent, e := store.Send(ctx, coach, session, id, a.digest(), "Aviso treino", "Mensagem da sessão")
	if e != nil || sent != id {
		t.Fatalf("send: %s %v", sent, e)
	}
	sent, e = store.Send(ctx, coach, session, id, a.digest(), "Aviso treino", "Mensagem da sessão")
	if e != nil || sent != id {
		t.Fatalf("duplicate confirmation: %s %v", sent, e)
	}
	for label, user := range map[string]uuid.UUID{"eligible": eligible, "same programme outsider": outsider, "not yet eligible": later} {
		visible, e := q.ListVisibleAnnouncements(ctx, dbgen.ListVisibleAnnouncementsParams{UserID: user, RowLimit: 50})
		if e != nil {
			t.Fatal(e)
		}
		found := false
		for _, v := range visible {
			if v.ID == id {
				found = true
			}
		}
		want := label == "eligible"
		if found != want {
			t.Errorf("%s list visible=%v", label, found)
		}
		unread, e := q.CountUnreadVisibleAnnouncements(ctx, user)
		if e != nil {
			t.Fatal(e)
		}
		_, detailErr := q.GetVisibleAnnouncement(ctx, dbgen.GetVisibleAnnouncementParams{ID: id, UserID: user})
		expectedUnread := baselineUnread[user]
		if want {
			expectedUnread++
		}
		if unread != expectedUnread {
			t.Errorf("%s unread count=%d expected=%d", label, unread, expectedUnread)
		}
		if want && detailErr != nil {
			t.Errorf("%s list/detail/unread mismatch %d %v", label, unread, detailErr)
		}
		if !want && !errors.Is(detailErr, pgx.ErrNoRows) {
			t.Errorf("%s detail=%v", label, detailErr)
		}
	}
	if err := q.RecordAnnouncementDelivery(ctx, dbgen.RecordAnnouncementDeliveryParams{AnnouncementID: id, UserID: eligible}); err != nil {
		t.Fatal(err)
	}
	if err := q.MarkAnnouncementRead(ctx, dbgen.MarkAnnouncementReadParams{AnnouncementID: id, UserID: eligible}); err != nil {
		t.Fatal(err)
	}
	readCount, err := q.CountUnreadVisibleAnnouncements(ctx, eligible)
	if err != nil || readCount != baselineUnread[eligible] {
		t.Fatalf("detail read/unread agreement %d %v", readCount, err)
	}
	visibleAfterRead, err := q.ListVisibleAnnouncements(ctx, dbgen.ListVisibleAnnouncementsParams{UserID: eligible, RowLimit: 50})
	if err != nil {
		t.Fatal(err)
	}
	readVisible := false
	for _, item := range visibleAfterRead {
		if item.ID == id {
			readVisible = item.ReadAt.Valid
		}
	}
	if !readVisible {
		t.Fatal("read announcement missing from list or still unread")
	}
	var announcements, targets, recipients, audit int
	e = owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM announcements WHERE id=$1),(SELECT count(*) FROM announcement_targets WHERE announcement_id=$1 AND target_type='SESSION'),(SELECT count(*) FROM announcement_session_recipients WHERE announcement_id=$1),(SELECT count(*) FROM announcement_audit_events WHERE announcement_id=$1)`, id).Scan(&announcements, &targets, &recipients, &audit)
	if e != nil || announcements != 1 || targets != 1 || recipients != 1 || audit != 2 {
		t.Fatalf("committed target/history count=%d/%d/%d/%d %v", announcements, targets, recipients, audit, e)
	}
	// A changed roster must force a fresh, explicit review; it cannot publish
	// the old payload to the broader or empty group.
	exec(`UPDATE users SET is_active=false WHERE id=$1`, eligible)
	if _, e = store.Send(ctx, coach, session, uuid.New(), a.digest(), "Outro aviso", "Não enviar"); !errors.Is(e, errCoachAnnouncementChanged) {
		t.Fatalf("stale roster: %v", e)
	}
	empty, e := store.Audience(ctx, coach, session)
	if e != nil || len(empty.Recipients) != 0 {
		t.Fatalf("empty authoritative roster: %+v %v", empty, e)
	}
	if _, e = store.Send(ctx, coach, session, uuid.New(), empty.digest(), "Outro aviso", "Não enviar"); !errors.Is(e, errCoachAnnouncementEmpty) {
		t.Fatalf("empty audience would become global: %v", e)
	}
	exec(`UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic send revoke' WHERE user_id=$2 AND revoked_at IS NULL`, admin, coach)
	if _, e = store.Send(ctx, coach, session, uuid.New(), empty.digest(), "Outro aviso", "Não enviar"); !errors.Is(e, errCoachAnnouncementScope) {
		t.Fatalf("revoked sender: %v", e)
	}
	var total int
	if e = owner.QueryRow(ctx, `SELECT count(*) FROM announcements WHERE title='Outro aviso' AND author_id=$1`, coach).Scan(&total); e != nil || total != 0 {
		t.Fatalf("failed send published=%d %v", total, e)
	}
	t.Log("exact audience, same-programme outsider, forged/empty/revoked, duplicate, list/detail/unread and historical target PASS")

}
