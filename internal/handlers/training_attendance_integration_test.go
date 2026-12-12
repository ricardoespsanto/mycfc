//go:build integration

package handlers

import (
	"context"
	"errors"
	"os"

	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Opt-in: TEST_DATABASE_URL must target an owned disposable database already
// provisioned with the current schema. This test creates synthetic records and
// intentionally retains the immutable attendance audit history.
func TestTrainingAttendancePostgresDesiredStateAndHistory(t *testing.T) {
	ctx := t.Context()
	pool := seasonTestPool(t)
	// Optional ACL inspection uses the already-provisioned hardened role name,
	// not a second runtime connection or synthetic grant. It documents the
	// accepted trusted-application boundary: committed events reject UPDATE/
	// DELETE via trigger, but a SQL-level app-role INSERT is not unforgeable.
	if role := os.Getenv("TEST_ATTENDANCE_RUNTIME_ROLE"); role != "" {
		var super, owner, stateDML, eventInsert, eventUpdate, eventDelete bool
		err := pool.QueryRow(ctx, `SELECT r.rolsuper,
 (SELECT c.relowner=r.oid FROM pg_class c WHERE c.oid='public.training_session_attendance_events'::regclass),
 has_table_privilege(r.rolname,'public.training_session_attendance','SELECT')
 AND has_table_privilege(r.rolname,'public.training_session_attendance','INSERT')
 AND has_table_privilege(r.rolname,'public.training_session_attendance','UPDATE'),
 has_table_privilege(r.rolname,'public.training_session_attendance_events','INSERT'),
 has_table_privilege(r.rolname,'public.training_session_attendance_events','UPDATE'),
 has_table_privilege(r.rolname,'public.training_session_attendance_events','DELETE')
 FROM pg_roles r WHERE r.rolname=$1`, role).Scan(&super, &owner, &stateDML, &eventInsert, &eventUpdate, &eventDelete)
		if err != nil || super || owner || !stateDML || !eventInsert {
			t.Fatalf("hardened runtime-role ACL probe: role=%q super=%t owner=%t stateDML=%t eventInsert=%t err=%v", role, super, owner, stateDML, eventInsert, err)
		}
		t.Logf("runtime ACL %q: state DML=%t event INSERT=%t UPDATE=%t DELETE=%t; committed-event UPDATE/DELETE trigger is not DB-unforgeable INSERT provenance", role, stateDML, eventInsert, eventUpdate, eventDelete)
	} else {
		t.Log("hardened runtime-role ACL probe NOT RUN (TEST_ATTENDANCE_RUNTIME_ROLE unset); transaction fixture uses TEST_DATABASE_URL role")
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	admin, coach, wrong, revoked, athlete, later := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	season, group, plan, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	eligibleMembership, laterMembership := uuid.New(), uuid.New()
	var programme uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM programmes WHERE code='Leisure'`).Scan(&programme); err != nil {
		t.Fatal(err)
	}
	for label, id := range map[string]uuid.UUID{"admin": admin, "coach": coach, "wrong": wrong, "revoked": revoked, "athlete": athlete, "later": later} {
		exec(`INSERT INTO users(id,name,email,password_hash,date_of_birth) VALUES($1,$2,$3,'hash','1990-01-01')`, id, "Attendance integration "+label, id.String()+"@example.test")
	}
	exec(`INSERT INTO user_platform_roles(user_id,role_id) SELECT $1,id FROM platform_roles WHERE code='ADMIN'`, admin)
	exec(`INSERT INTO seasons(id,code,name,starts_on,ends_on) VALUES($1,$2,'Attendance integration season','2026-10-01','2027-06-30')`, season, "A"+uuid.NewString()[:8])
	for _, id := range []uuid.UUID{coach, revoked} {
		exec(`INSERT INTO staff_grants(user_id,capability,programme_id,granted_by_id) VALUES($1,'COACH',$2,$3)`, id, programme, admin)
	}
	exec(`UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic revoked' WHERE user_id=$2`, admin, revoked)
	exec(`INSERT INTO training_groups(id,name,programme_id,created_by_id) VALUES($1,'Attendance integration group',$2,$3)`, group, programme, admin)
	for _, m := range []struct {
		user, membership uuid.UUID
		start            string
	}{{athlete, eligibleMembership, "2026-11-01"}, {later, laterMembership, "2026-11-20"}} {
		exec(`INSERT INTO user_memberships(id,user_id,programme_id,season_id,starts_on) VALUES($1,$2,$3,$4,$5::date)`, m.membership, m.user, programme, season, m.start)
		change, placement := uuid.New(), uuid.New()
		// The destination/change FKs are deferred and must commit together.
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO training_placement_changes(id,subject_user_id,programme_id,season_id,kind,destination_placement_id,effective_on,actor_user_id,canonical_command,head_revision) VALUES($1,$2,$3,$4,'JOIN',$5,$6::date,$7,'{}'::jsonb,1)`, change, m.user, programme, season, placement, m.start, admin); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO training_group_placements(id,subject_user_id,programme_id,group_id,starts_on,change_id) VALUES($1,$2,$3,$4,$5::date,$6)`, placement, m.user, programme, group, m.start, change); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO training_plans(id,title,programme_id,training_group_id,season_id,week_start,created_by_id) VALUES($1,'Attendance integration week',$2,$3,$4,'2026-11-09',$5)`, plan, programme, group, season, admin)
	exec(`INSERT INTO training_sessions(id,plan_id,title,starts_at,ends_at,created_by_id) VALUES($1,$2,'Attendance integration session','2026-11-12 10:00+00','2026-11-12 11:00+00',$3)`, session, plan, admin)
	store := PostgresTrainingAttendanceStore{Pool: pool}
	roster, err := store.List(ctx, coach, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(roster) != 1 || roster[0].MembershipID != eligibleMembership || roster[0].State != "UNMARKED" || roster[0].Version != 0 {
		t.Fatalf("date-effective roster: %+v", roster)
	}
	for _, tc := range []struct {
		name              string
		actor, membership uuid.UUID
	}{{"wrong scope", wrong, eligibleMembership}, {"already revoked", revoked, eligibleMembership}, {"not yet eligible", coach, laterMembership}, {"unknown membership", coach, uuid.New()}} {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.Set(ctx, tc.actor, session, tc.membership, "PRESENT", 0); !errors.Is(err, errAttendanceScope) {
				t.Fatalf("expected scope/roster denial, got %v", err)
			}
		})
	}
	if err := store.Set(ctx, coach, session, eligibleMembership, "PRESENT", 0); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, coach, session, eligibleMembership, "PRESENT", 0); err != nil {
		t.Fatal("duplicate desired state: ", err)
	}
	roster, err = store.List(ctx, coach, session)
	if err != nil || len(roster) != 1 || roster[0].State != "PRESENT" || roster[0].Version != 1 {
		t.Fatalf("committed read: %+v %v", roster, err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM training_session_attendance_events WHERE session_id=$1`, session).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate added audit event: %d %v", count, err)
	}
	var wg sync.WaitGroup
	var results [2]error
	for i, desired := range []string{"ABSENT", "UNMARKED"} {
		wg.Add(1)
		go func(i int, desired string) {
			defer wg.Done()
			writeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			results[i] = store.Set(writeCtx, coach, session, eligibleMembership, desired, 1)
		}(i, desired)
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) {
		t.Fatalf("concurrent results: %v / %v", results[0], results[1])
	}
	for _, err := range results {
		if err != nil && !errors.Is(err, errAttendanceStale) {
			t.Fatalf("not a stale conflict: %v", err)
		}
	}
	roster, err = store.List(ctx, coach, session)
	if err != nil || roster[0].Version != 2 {
		t.Fatalf("concurrent committed version: %+v %v", roster, err)
	}
	if roster[0].State != "UNMARKED" {
		if err := store.Set(ctx, coach, session, eligibleMembership, "UNMARKED", 2); err != nil {
			t.Fatal("correction: ", err)
		}
	}
	roster, err = store.List(ctx, coach, session)
	if err != nil || roster[0].State != "UNMARKED" {
		t.Fatalf("unmarked correction: %+v %v", roster, err)
	}
	rows, err := pool.Query(ctx, `SELECT from_state,to_state,version,actor_user_id,group_id,session_on FROM training_session_attendance_events WHERE session_id=$1 ORDER BY version`, session)
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		from, to     string
		version      int64
		actor, group uuid.UUID
		on           time.Time
	}
	var events []event
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.from, &e.to, &e.version, &e.actor, &e.group, &e.on); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if len(events) < 2 || len(events) > 3 || events[0].from != "UNMARKED" || events[0].to != "PRESENT" {
		t.Fatalf("first audit transition: %+v", events)
	}
	previous := "UNMARKED"
	for i, e := range events {
		if e.from != previous || e.version != int64(i+1) || e.actor != coach || e.group != group || e.on.Format("2006-01-02") != "2026-11-12" {
			t.Fatalf("audit actor/from/to/version/context: %+v", events)
		}
		previous = e.to
	}
	if previous != "UNMARKED" {
		t.Fatalf("last correction: %+v", events)
	}
	// A committed administrator-role revocation must win while Set is
	// actually waiting on that row, rather than being checked only after a
	// conveniently completed change. This actor has no COACH grant.
	var adminScoped bool
	if err := pool.QueryRow(ctx, `SELECT public.training_placement_actor_scope($1,$2)`, admin, group).Scan(&adminScoped); err != nil || !adminScoped {
		t.Fatalf("admin fixture not initially scoped: %v %v", adminScoped, err)
	}
	revokeTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	roleID := uuid.Nil
	if err = revokeTx.QueryRow(ctx, `DELETE FROM user_platform_roles WHERE user_id=$1 RETURNING role_id`, admin).Scan(&roleID); err != nil {
		_ = revokeTx.Rollback(ctx)
		t.Fatal(err)
	}
	if roleID == uuid.Nil {
		_ = revokeTx.Rollback(ctx)
		t.Fatal("admin role deletion missing")
	}
	blockedWrite := make(chan error, 1)
	go func() {
		writeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		blockedWrite <- store.Set(writeCtx, admin, session, eligibleMembership, "ABSENT", roster[0].Version)
	}()
	observedWait := false
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND strpos(query,'SELECT role_id FROM public.user_platform_roles')>0)`).Scan(&observedWait); err != nil {
			break
		}
		if observedWait {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || !observedWait {
		_ = revokeTx.Rollback(ctx)
		<-blockedWrite
		t.Fatalf("admin writer not observed waiting on role row: %v %v", observedWait, err)
	}
	if err = revokeTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-blockedWrite; !errors.Is(err, errAttendanceScope) {
		t.Fatalf("committed admin revocation did not deny in-flight write: %v", err)
	}
	var finalVersion int64
	if err = pool.QueryRow(ctx, `SELECT version FROM training_session_attendance WHERE session_id=$1 AND membership_id=$2`, session, eligibleMembership).Scan(&finalVersion); err != nil || finalVersion != roster[0].Version {
		t.Fatalf("revoked admin changed attendance: %d %v", finalVersion, err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM training_session_attendance_events WHERE session_id=$1`, session).Scan(&count); err != nil || count != len(events) {
		t.Fatalf("revoked admin appended audit event: %d vs %d %v", count, len(events), err)
	}
	exec(`UPDATE staff_grants SET revoked_at=clock_timestamp(),revoked_by_id=$1,revoke_reason='Synthetic post-write revoke' WHERE user_id=$2 AND revoked_at IS NULL`, admin, coach)
	if err := store.Set(ctx, coach, session, eligibleMembership, "ABSENT", roster[0].Version); !errors.Is(err, errAttendanceScope) {
		t.Fatalf("post-write revoked authority: %v", err)
	}
	var publications, prescriptions, outcomes int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM training_plan_publications WHERE plan_id=$1),(SELECT count(*) FROM training_prescriptions WHERE session_id=$2),(SELECT count(*) FROM training_session_outcomes WHERE session_id=$2)`, plan, session).Scan(&publications, &prescriptions, &outcomes); err != nil || publications != 0 || prescriptions != 0 || outcomes != 0 {
		t.Fatalf("unrelated writes: %d/%d/%d %v", publications, prescriptions, outcomes, err)
	}
	t.Logf("disposable PG verified: roster=1, audit events=%d, final=UNMARKED, concurrent stale, current revocation, no publication/prescription/outcome", len(events))

}
