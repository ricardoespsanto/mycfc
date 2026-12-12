//go:build integration

package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cfcoimbra/mycfc/internal/releasecontract"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Opt-in real predecessor command path: set this to an isolated, read-only
// archive of the reviewed c8cd predecessor source (not the running preview).
// Normal integration runs skip when the archived predecessor is unavailable.
func TestNormalPreSelfReportCommandUpgrade(t *testing.T) {
	oldSource := os.Getenv("MYCFC_PRE_SELF_REPORT_SOURCE")
	if oldSource == "" {
		t.Skip("set MYCFC_PRE_SELF_REPORT_SOURCE to archived c8cd source")
	}
	f := newRecipientSchemaFixture(t, true)
	parsed, err := url.Parse(f.url)
	if err != nil {
		t.Fatal(err)
	}
	port := parsed.Port()
	dir := t.TempDir()
	build := func(source, name string) string {
		t.Helper()
		binary := filepath.Join(dir, name)
		cmd := exec.Command("go", "build", "-buildvcs=false", "-o", binary, "./cmd/server")
		cmd.Dir = source
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v: %s", name, err, output)
		}
		return binary
	}
	old := build(oldSource, "old-server")
	current := build(filepath.Join("..", ".."), "candidate-server")
	config := []string{
		"APP_ENV=local", "APP_VERSION=test", "GIT_SHA=" + strings.Repeat("0", 40), "BASE_URL=http://localhost:8080",
		"DATABASE_URL=", "DB_HOST=127.0.0.1", "DB_PORT=" + port, "DB_NAME=mycfc", "DB_SSLMODE=disable",
		"DB_USER=" + f.roles.AppUsername, "APP_DB_USER=" + f.roles.AppUsername, "APP_DB_PASSWORD=" + f.roles.AppPassword,
		"POSTGRES_USER=acceptance", "POSTGRES_PASSWORD=fixture-placeholder",
		"MIGRATION_DB_USER=" + f.roles.MigrationUsername, "MIGRATION_DB_PASSWORD=" + f.roles.MigrationPassword,
		"MEDIA_CLEANUP_DB_USER=" + f.roles.MediaCleanupUsername, "MEDIA_CLEANUP_DB_PASSWORD=" + f.roles.MediaCleanupPassword,
		"DATA_RETENTION_DB_USER=" + f.roles.DataRetentionUsername, "DATA_RETENTION_DB_PASSWORD=" + f.roles.DataRetentionPassword,
		"CSRF_AUTH_KEY_B64=MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		"EMAIL_VERIFICATION_HMAC_KEY_B64=YWJjZGVmMDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODk=",
		"SMTP_HOST=localhost", "SMTP_PORT=1025", "SMTP_FROM_ADDRESS=mycfc@example.test", "SMTP_FROM_NAME=MyCFC", "SMTP_TLS_MODE=none",
		"AWS_REGION=eu-west-1", "S3_BUCKET_NAME=mycfc-local", "S3_ENDPOINT=http://localhost:9000", "S3_FORCE_PATH_STYLE=true",
		"GALLERY_URL=https://example.invalid/gallery", "PRIVACY_NOTICE_URL=http://localhost:8080/legal/privacidade", "COOKIE_NOTICE_URL=http://localhost:8080/legal/cookies", "DATA_RIGHTS_CONTACT=privacy@example.test",
		"CONSENT_TERMS_VERSION=dev-v1", "CONSENT_TERMS_SHA256=" + strings.Repeat("0", 64), "CONSENT_TERMS_URL=http://localhost:8080/legal/termos",
		"CONSENT_IMAGE_VERSION=dev-v1", "CONSENT_IMAGE_SHA256=" + strings.Repeat("0", 64), "CONSENT_IMAGE_URL=http://localhost:8080/legal/imagem",
		"CONSENT_MINOR_VERSION=dev-v1", "CONSENT_MINOR_SHA256=" + strings.Repeat("0", 64), "CONSENT_MINOR_URL=http://localhost:8080/legal/menores",
	}
	// The bootstrap login's password is the disposable fixture's URL password.
	rootPassword, _ := parsed.User.Password()
	config = append(config, "DB_PASSWORD="+f.roles.AppPassword)
	for i, v := range config {
		if strings.HasPrefix(v, "POSTGRES_PASSWORD=") {
			config[i] = "POSTGRES_PASSWORD=" + rootPassword
		}
	}
	run := func(binary, action string, args ...string) {
		t.Helper()
		cmd := exec.Command(binary, append([]string{action}, args...)...)
		endpoint := *parsed
		if action == "migrate" {
			endpoint.User = url.UserPassword(f.roles.MigrationUsername, f.roles.MigrationPassword)
		}
		cmd.Env = append(append(os.Environ(), config...), "DATABASE_URL="+endpoint.String())
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v: %s", filepath.Base(binary), action, err, output)
		}
	}
	run(old, "fresh-init-db", "--confirm-empty")
	cfg, err := pgx.ParseConfig(f.url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.User = f.roles.MigrationUsername
	cfg.Password = f.roles.MigrationPassword
	low, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer low.Close(context.Background())
	digest, err := migrationLedgerDigest(t.Context(), low)
	if err != nil || digest != releasecontract.NormalPreSelfReportDigest {
		t.Fatalf("actual old ledger digest=%q %v", digest, err)
	}
	if _, err = InspectTrainingRecipientParent(t.Context(), low, digest); err != nil {
		t.Fatalf("old 87 parent rejected: %v", err)
	}
	// Unknown inventory remains rejected without altering the committed ledger.
	tx, err := low.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	recipientSchemaExec(t, tx, `INSERT INTO mycfc_meta.schema_migrations(version) VALUES('synthetic_unknown_inventory')`)
	if _, err = InspectTrainingRecipientParent(t.Context(), tx, digest); err == nil || !strings.Contains(err.Error(), "inventory mismatch") {
		t.Fatalf("unknown inventory not specifically refused: %v", err)
	}
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	webCfg := cfg.Copy()
	webCfg.User = f.roles.AppUsername
	webCfg.Password = f.roles.AppPassword
	web, err := pgx.ConnectConfig(t.Context(), webCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close(context.Background())
	actor, subject, membership, group, plan, session, publication := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	season := uuid.New()
	for _, id := range []uuid.UUID{actor, subject} {
		recipientSchemaExec(t, web, `INSERT INTO users(id,name,email,password_hash,date_of_birth) VALUES($1,'Pre-upgrade',$2,'hash','1980-01-01')`, id, id.String()+"@example.test")
	}
	recipientSchemaExec(t, web, `INSERT INTO seasons(id,code,name,starts_on,ends_on) VALUES($1,'UPGRADE','Upgrade season',CURRENT_DATE-365,CURRENT_DATE+400)`, season)
	var programme uuid.UUID
	if err = web.QueryRow(t.Context(), `SELECT id FROM programmes WHERE code='Leisure'`).Scan(&programme); err != nil {
		t.Fatal(err)
	}
	recipientSchemaExec(t, web, `INSERT INTO user_memberships(id,user_id,season_id,programme_id,starts_on,ends_on) VALUES($1,$2,$3,$4,CURRENT_DATE,CURRENT_DATE+300)`, membership, subject, season, programme)
	recipientSchemaExec(t, web, `INSERT INTO training_groups(id,name,programme_id,created_by_id) VALUES($1,'Upgrade group',$2,$3)`, group, programme, actor)
	recipientSchemaExec(t, web, `INSERT INTO training_plans(id,title,programme_id,training_group_id,season_id,week_start,created_by_id) VALUES($1,'Upgrade week',$2,$3,$4,date_trunc('week',CURRENT_DATE)::date,$5)`, plan, programme, group, season, actor)
	recipientSchemaExec(t, web, `INSERT INTO training_sessions(id,plan_id,title,starts_at,ends_at,created_by_id) VALUES($1,$2,'Upgrade session',(CURRENT_DATE::timestamp AT TIME ZONE 'Europe/Lisbon'),(CURRENT_DATE::timestamp AT TIME ZONE 'Europe/Lisbon')+interval '1 minute',$3)`, session, plan, actor)
	var source time.Time
	if err = web.QueryRow(t.Context(), `SELECT updated_at FROM training_plans WHERE id=$1`, plan).Scan(&source); err != nil {
		t.Fatal(err)
	}
	recipientSchemaExec(t, web, `INSERT INTO training_plan_publications(id,plan_id,revision,source_updated_at,change_summary,published_by_id) VALUES($1,$2,1,$3,'Pre-upgrade publication',$4)`, publication, plan, source, actor)
	recipientSchemaExec(t, web, `INSERT INTO training_session_attendance(session_id,membership_id,state,version,updated_by_id) VALUES($1,$2,'PRESENT',1,$3)`, session, membership, actor)
	// Honor the existing initial-transition requirement: stop the synthetic
	// publisher, prevent new sessions, and demonstrate no remaining backend.
	if err = web.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	recipientSchemaExec(t, f.root, `ALTER ROLE recipient_web NOLOGIN`)
	run(current, "migrate")
	recipientSchemaExec(t, f.root, `ALTER ROLE recipient_web LOGIN`)
	web, err = pgx.ConnectConfig(t.Context(), webCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close(context.Background())
	digest, err = migrationLedgerDigest(t.Context(), low)
	if err != nil || digest != releasecontract.NormalFinalDigest {
		t.Fatalf("new ledger digest=%q %v", digest, err)
	}
	var gotPublication, gotSession, gotMember uuid.UUID
	var state string
	var count int
	if err = web.QueryRow(t.Context(), `SELECT p.id,s.id,a.membership_id,a.state FROM training_plan_publications p JOIN training_sessions s ON s.plan_id=p.plan_id JOIN training_session_attendance a ON a.session_id=s.id WHERE p.id=$1`, publication).Scan(&gotPublication, &gotSession, &gotMember, &state); err != nil || gotPublication != publication || gotSession != session || gotMember != membership || state != "PRESENT" {
		t.Fatalf("historical IDs/state changed: %v %v %v %s %v", gotPublication, gotSession, gotMember, state, err)
	}
	if err = web.QueryRow(t.Context(), `SELECT count(*) FROM training_session_attendance WHERE session_id=$1`, session).Scan(&count); err != nil || count != 1 {
		t.Fatalf("attendance changed: %d %v", count, err)
	}
	for _, table := range []string{"training_session_self_reports", "training_session_self_report_events"} {
		var present bool
		if err = web.QueryRow(t.Context(), `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present); err != nil || !present {
			t.Fatalf("table %s unavailable: %v", table, err)
		}
	}
	var canRead, canWrite, canAppend, immutable bool
	if err = web.QueryRow(t.Context(), `SELECT has_table_privilege(current_user,'public.training_session_self_reports','SELECT'),has_table_privilege(current_user,'public.training_session_self_reports','INSERT,UPDATE'),has_table_privilege(current_user,'public.training_session_self_report_events','INSERT'),EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid='public.training_session_self_report_events'::regclass AND tgname='training_session_self_report_events_immutable' AND tgenabled IN ('O','A'))`).Scan(&canRead, &canWrite, &canAppend, &immutable); err != nil || !canRead || !canWrite || !canAppend || !immutable {
		t.Fatalf("runtime role rights read=%t write=%t append=%t immutable=%t err=%v", canRead, canWrite, canAppend, immutable, err)
	}
	if _, err = InspectTrainingRecipientParent(t.Context(), low, digest); err != nil {
		t.Fatalf("upgraded final inventory rejected: %v", err)
	}
}

func migrationLedgerDigest(ctx context.Context, conn *pgx.Conn) (string, error) {
	var versions []string
	err := conn.QueryRow(ctx, `SELECT array_agg(version ORDER BY version COLLATE "C") FROM mycfc_meta.schema_migrations`).Scan(&versions)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(strings.Join(versions, "\n")))
	return fmt.Sprintf("%x", sum), nil
}
