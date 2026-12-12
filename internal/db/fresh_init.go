package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cfcoimbra/mycfc/internal/releasecontract"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// FreshInitializeDatabase is an explicit, empty-database-only alternative to
// the predecessor-bound disposable replacement. It never drops or adopts data.
// Run it with the bootstrap superuser, using existing, operator-supplied role
// credentials. A separate `admin create` step provisions the first adult admin.
func FreshInitializeDatabase(ctx context.Context, conn interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Begin(context.Context) (pgx.Tx, error)
}, database string, roles RoleCredentials) (resultErr error) {
	if err := validateBootstrapInput(database, roles); err != nil {
		return err
	}
	if strings.TrimSpace(roles.MediaCleanupUsername) == "" || strings.TrimSpace(roles.MediaCleanupPassword) == "" ||
		strings.TrimSpace(roles.DataRetentionUsername) == "" || strings.TrimSpace(roles.DataRetentionPassword) == "" {
		return errors.New("fresh initialization requires both maintenance login credentials")
	}
	if _, err := conn.Exec(ctx, "SELECT pg_catalog.pg_advisory_lock(pg_catalog.hashtext('mycfc-explicit-fresh-init'::pg_catalog.text)::pg_catalog.int8)"); err != nil {
		return fmt.Errorf("lock fresh initialization: %w", err)
	}
	defer func() {
		var unlocked bool
		if err := conn.QueryRow(ctx, `SELECT /* fresh initialization unlock */ pg_catalog.pg_advisory_unlock(pg_catalog.hashtext('mycfc-explicit-fresh-init'::pg_catalog.text)::pg_catalog.int8)`).Scan(&unlocked); err != nil || !unlocked {
			resultErr = errors.Join(resultErr, errors.New("fresh initialization session cleanup failed"))
		}
	}()
	allowed, err := IsTrainingRecipientEmptyTarget(ctx, conn, database)
	if err != nil {
		return fmt.Errorf("inspect empty database: %w", err)
	}
	if !allowed {
		return errors.New("fresh initialization refused: requires the named empty database and bootstrap superuser; existing databases use the separate guarded upgrade path")
	}
	if err := BootstrapRoles(ctx, conn, database, roles); err != nil {
		return fmt.Errorf("fresh bootstrap roles: %w", err)
	}
	if _, err := conn.Exec(ctx, "SET ROLE "+quoteIdentifier(roles.MigrationUsername)); err != nil {
		return fmt.Errorf("assume migration role: %w", err)
	}
	assumedRole := true
	defer func() {
		if assumedRole {
			if _, err := conn.Exec(ctx, "RESET ROLE"); err != nil {
				resultErr = errors.Join(resultErr, errors.New("fresh initialization role cleanup failed"))
			}
		}
	}()
	if err := ApplyBaselineAndHarden(ctx, conn, database, roles); err != nil {
		return fmt.Errorf("fresh baseline and migrations: %w", err)
	}
	if _, err := conn.Exec(ctx, "RESET ROLE"); err != nil {
		return fmt.Errorf("restore bootstrap role: %w", err)
	}
	assumedRole = false
	// This private receipt is NOT a disposable-reset completion marker. Its
	// superuser-owned rows are read-only for the migration identity.
	for _, sql := range []string{
		"CREATE SCHEMA mycfc_fresh_init",
		"REVOKE ALL ON SCHEMA mycfc_fresh_init FROM PUBLIC",
		"CREATE TABLE mycfc_fresh_init.receipt(database_name text PRIMARY KEY, version text NOT NULL, candidate text NOT NULL, schema_digest text NOT NULL)",
		"REVOKE ALL ON TABLE mycfc_fresh_init.receipt FROM PUBLIC",
		"GRANT USAGE ON SCHEMA mycfc_fresh_init TO " + quoteIdentifier(roles.MigrationUsername),
		"GRANT SELECT ON mycfc_fresh_init.receipt TO " + quoteIdentifier(roles.MigrationUsername),
	} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return fmt.Errorf("record private fresh initialization receipt: %w", err)
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO mycfc_fresh_init.receipt(database_name,version,candidate,schema_digest) VALUES($1,$2,$3,$4)`, database, releasecontract.Version, releasecontract.Candidate, EmbeddedMigrationDigest()); err != nil {
		return fmt.Errorf("seal private fresh initialization receipt: %w", err)
	}
	return nil
}

// FreshInitializationMatches is read-only and never substitutes for the
// predecessor-bound disposable completion. It binds the protected genesis
// to the stamped binary and the ACTUAL migration ledger and schema contract.
func FreshInitializationMatches(ctx context.Context, conn interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Begin(context.Context) (pgx.Tx, error)
}, database, version, candidate string) (bool, error) {
	return FreshInitializationMatchesWithInspector(ctx, conn, conn, "", database, version, candidate)
}

// FreshInitializationMatchesWithInspector keeps migration-owned objects off the
// bootstrap session. Inspector must authenticate independently as the expected
// non-superuser migration login; SET ROLE on a bootstrap session is rejected.
// The compatibility wrapper above is safe only for a migration-authenticated
// connection. Neither entry point widens the accepted release lineage.
func FreshInitializationMatchesWithInspector(ctx context.Context, receiptConn interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, inspector FreshInitializationInspector, migrationRole, database, version, candidate string) (bool, error) {
	var exists bool
	if err := receiptConn.QueryRow(ctx, `SELECT pg_catalog.to_regclass('mycfc_fresh_init.receipt') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return false, err
	}
	// The migration login owns the application schema and can create a matching
	// ledger and a lookalike receipt. Only the bootstrap superuser can have
	// created the private receipt; never trust its contents alone.
	var protected bool
	if err := receiptConn.QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
  JOIN pg_catalog.pg_roles owner ON owner.oid OPERATOR(pg_catalog.=) c.relowner AND owner.oid OPERATOR(pg_catalog.=) n.nspowner
  WHERE n.nspname OPERATOR(pg_catalog.=) 'mycfc_fresh_init' AND c.relname OPERATOR(pg_catalog.=) 'receipt'
    AND c.relkind OPERATOR(pg_catalog.=) 'r' AND owner.rolsuper
)`).Scan(&protected); err != nil {
		return false, err
	}
	if !protected {
		return false, errors.New("fresh initialization receipt is not bootstrap-superuser-owned")
	}
	var receipt bool
	var genesisVersion, genesisCandidate, receiptDigest string
	if err := receiptConn.QueryRow(ctx, `SELECT pg_catalog.count(*) OPERATOR(pg_catalog.=) 1 AND pg_catalog.bool_and(database_name OPERATOR(pg_catalog.=) $1),
    coalesce(pg_catalog.max(version),''), coalesce(pg_catalog.max(candidate),''), coalesce(pg_catalog.max(schema_digest),'') FROM mycfc_fresh_init.receipt`,
		database).Scan(&receipt, &genesisVersion, &genesisCandidate, &receiptDigest); err != nil {
		return false, err
	}
	genesis := genesisVersion == releasecontract.FreshGenesisVersion && genesisCandidate == releasecontract.FreshGenesisCandidate && receiptDigest == releasecontract.FreshGenesisDigest
	if !receipt || EmbeddedMigrationDigest() != releasecontract.NormalFinalDigest ||
		!releasecontract.CompatibleFreshGenesis(database, version, candidate, genesisVersion, genesisCandidate) ||
		!(genesis || receiptDigest == EmbeddedMigrationDigest() && genesisVersion == version && genesisCandidate == candidate) {
		return false, errors.New("fresh initialization receipt identity mismatch")
	}
	tx, ledgerDigest, err := inspectFreshInitializationLedger(ctx, receiptConn, inspector, migrationRole, database)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Before the reviewed forward migration, the original protected receipt
	// still has its genesis ledger. After migration, the immutable receipt
	// remains genesis-owned while the actual ledger advances to this binary.
	if ledgerDigest != EmbeddedMigrationDigest() && !(genesis && (ledgerDigest == releasecontract.FreshGenesisDigest || ledgerDigest == releasecontract.NormalParentDigest || ledgerDigest == releasecontract.NormalRecipientParentDigest || ledgerDigest == releasecontract.NormalPreAttendanceDigest || ledgerDigest == releasecontract.NormalPreCoachNotesDigest || ledgerDigest == releasecontract.NormalPreSessionAudienceDigest || ledgerDigest == releasecontract.NormalPreSelfReportDigest)) {
		return false, errors.New("fresh initialization ledger mismatch")
	}
	if err := VerifyDatedParticipationContract(ctx, tx); err != nil {
		return false, errors.New("fresh initialization schema mismatch")
	}
	if _, err := InspectTrainingRecipientParent(ctx, tx, ledgerDigest); err != nil {
		return false, err
	}
	if err := tx.Rollback(ctx); err != nil {
		return false, errors.New("fresh initialization inspection cleanup failed")
	}
	return true, nil
}
