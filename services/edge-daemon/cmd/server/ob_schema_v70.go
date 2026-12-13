// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin PRD v70: Idempotent Schema & Starter Master-Data Bootstrapper.
// Ensures multi-factory, 5-role RBAC users, 13 master lists, IE per-factory settings,
// and standard apparel fault/machine/section/product catalogs are seeded per tenant.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

var obSeededTenantsV70 sync.Map

func execWithSavepointV70(ctx context.Context, tx *sql.Tx, spName, ddl string, args ...any) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT "+spName); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, ddl, args...); err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+spName)
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+spName)
		return err
	}
	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+spName)
	return nil
}

// ensureOBSchemaAndSeedV70 ensures starter factory FAC-01, 5-role users, lines,
// product types, sections, 24 machine types, IE settings, and fault types exist for tenant.
var obSchemaDDLCheckedV70 atomic.Bool

func ensureOBCoreDDLOnceV70(ctx context.Context, tx *sql.Tx) {
	if obSchemaDDLCheckedV70.Load() {
		return
	}
	_ = execWithSavepointV70(ctx, tx, "sp_ob_widen_status_v70", `
		DO $$
		DECLARE r RECORD;
		BEGIN
			FOR r IN
				SELECT conname
				FROM pg_constraint
				WHERE conrelid = 'public.operation_bulletins_v59'::regclass
				  AND contype = 'c'
				  AND pg_get_constraintdef(oid) ILIKE '%status%'
			LOOP
				EXECUTE format('ALTER TABLE public.operation_bulletins_v59 DROP CONSTRAINT IF EXISTS %I', r.conname);
			END LOOP;
		END $$;
		ALTER TABLE public.operation_bulletins_v59
			ADD CONSTRAINT operation_bulletins_v59_status_check
			CHECK (status IN (
				'DRAFT','SUBMITTED','MANAGER_REVIEWED','RETURNED',
				'APPROVED','IN_PRODUCTION','CHANGE_FOR_APPROVAL',
				'COMPLETED','CANCELLED','WITHDRAWN'
			));
		ALTER TABLE public.operation_bulletins_v59
			ADD COLUMN IF NOT EXISTS bulletin_code TEXT NOT NULL DEFAULT '',
			ADD COLUMN IF NOT EXISTS factory_id TEXT NOT NULL DEFAULT 'FAC-01',
			ADD COLUMN IF NOT EXISTS line_id TEXT NOT NULL DEFAULT 'LINE-01',
			ADD COLUMN IF NOT EXISTS product_type TEXT NOT NULL DEFAULT '',
			ADD COLUMN IF NOT EXISTS proposed_by TEXT NOT NULL DEFAULT '',
			ADD COLUMN IF NOT EXISTS proposed_at TIMESTAMPTZ,
			ADD COLUMN IF NOT EXISTS parent_approved_id UUID,
			ADD COLUMN IF NOT EXISTS withdrawn_at TIMESTAMPTZ,
			ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ,
			ADD COLUMN IF NOT EXISTS completed_at TIMESTAMPTZ;
	`)
	obSchemaDDLCheckedV70.Store(true)
}

func ensureOBSchemaAndSeedV70(ctx context.Context, tx *sql.Tx, tenant string) {
	if tx != nil {
		ensureOBCoreDDLOnceV70(ctx, tx)
	}
	tenant = strings.TrimSpace(tenant)
	if tenant == "" || tx == nil {
		return
	}
	if _, ok := obSeededTenantsV70.Load(tenant); ok {
		return
	}

	// Best-effort DDL ensure in case a fresh dev DB did not run migration 0029 yet.
	ddls := []string{
		`CREATE TABLE IF NOT EXISTS public.ob_factories_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL,
			name varchar(160) NOT NULL,
			address text NOT NULL DEFAULT '',
			timezone varchar(64) NOT NULL DEFAULT 'Asia/Kolkata',
			active boolean NOT NULL DEFAULT true,
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_users_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			user_id varchar(64) NOT NULL,
			username varchar(128) NOT NULL,
			display_name varchar(160) NOT NULL DEFAULT '',
			email varchar(160) NOT NULL DEFAULT '',
			roles text[] NOT NULL DEFAULT ARRAY['VIEWER']::text[],
			allowed_factory_ids text[] NOT NULL DEFAULT ARRAY['FAC-01']::text[],
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, user_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_lines_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			line_id varchar(64) NOT NULL,
			name varchar(160) NOT NULL,
			workstation_count integer NOT NULL DEFAULT 36,
			default_working_hours numeric(5,2) NOT NULL DEFAULT 8.00,
			notes text NOT NULL DEFAULT '',
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id, line_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_product_types_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			product_type_id varchar(64) NOT NULL,
			name varchar(160) NOT NULL,
			description text NOT NULL DEFAULT '',
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id, product_type_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_sections_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			section_id varchar(64) NOT NULL,
			name varchar(160) NOT NULL,
			stage_order integer NOT NULL DEFAULT 30,
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id, section_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_machine_types_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			machine_type_id varchar(64) NOT NULL,
			name varchar(160) NOT NULL,
			canonical_class varchar(80) NOT NULL DEFAULT '',
			is_manual boolean NOT NULL DEFAULT false,
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id, machine_type_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_holiday_calendar_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			holiday_date date NOT NULL,
			description varchar(200) NOT NULL DEFAULT '',
			is_weekly_off boolean NOT NULL DEFAULT false,
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id, holiday_date)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_fault_types_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			fault_type_id varchar(64) NOT NULL,
			code varchar(32) NOT NULL DEFAULT '',
			description varchar(240) NOT NULL,
			severity varchar(24) NOT NULL DEFAULT 'MAJOR',
			applicable_operations text[] NOT NULL DEFAULT ARRAY['ALL']::text[],
			active boolean NOT NULL DEFAULT true,
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id, fault_type_id)
		)`,
		`CREATE TABLE IF NOT EXISTS public.ob_ie_settings_v70 (
			id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
			tenant_id varchar(64) NOT NULL,
			factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
			second_op_pct numeric(5,2) NOT NULL DEFAULT 85.00,
			third_op_pct numeric(5,2) NOT NULL DEFAULT 75.00,
			green_min_pct numeric(5,2) NOT NULL DEFAULT 85.00,
			amber_min_pct numeric(5,2) NOT NULL DEFAULT 60.00,
			default_eff_pct numeric(5,2) NOT NULL DEFAULT 75.00,
			min_steady_sam_minutes numeric(6,2) NOT NULL DEFAULT 60.00,
			weekly_off_days integer[] NOT NULL DEFAULT ARRAY[0]::integer[],
			updated_by varchar(64) NOT NULL DEFAULT 'system',
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			UNIQUE (tenant_id, factory_id)
		)`,
	}
	for i, q := range ddls {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_ddl_%d", i), q)
	}

	// 1. Seed default Factory FAC-01
	_ = execWithSavepointV70(ctx, tx, "sp_ob_v70_fac", `
		INSERT INTO public.ob_factories_v70 (tenant_id, factory_id, name, timezone, active)
		VALUES ($1, 'FAC-01', 'Primary Garment Factory (FAC-01)', 'Asia/Kolkata', true)
		ON CONFLICT (tenant_id, factory_id) DO NOTHING`, tenant)

	// 2. Seed default 5-Role Accounts (PRD p. 3: IE, PRODUCTION_MANAGER, VIEWER, SYSTEM_ADMIN, CUTTING)
	seedUsers := []struct {
		id, username, display string
		roles                 []string
	}{
		{"ie-lead", "ie-lead", "Senior Industrial Engineer", []string{"IE"}},
		{"prod-manager", "prod-manager", "Production Manager", []string{"PRODUCTION_MANAGER"}},
		{"viewer", "viewer", "Shopfloor Supervisor (Viewer)", []string{"VIEWER"}},
		{"sys-admin", "sys-admin", "System Administrator", []string{"SYSTEM_ADMIN"}},
		{"cutting-lead", "cutting-lead", "Cutting Tag Mapper", []string{"CUTTING"}},
		{"dev1", "dev1", "Factory Multi-Role Lead (SoD Enforced)", []string{"IE", "PRODUCTION_MANAGER", "SYSTEM_ADMIN", "CUTTING", "VIEWER"}},
	}
	for i, u := range seedUsers {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_usr_%d", i), `
			INSERT INTO public.ob_users_v70 (tenant_id, user_id, username, display_name, roles, allowed_factory_ids, active)
			VALUES ($1, $2, $3, $4, $5::text[], ARRAY['FAC-01']::text[], true)
			ON CONFLICT (tenant_id, user_id) DO NOTHING`,
			tenant, u.id, u.username, u.display, pgTextArrayLiteral(u.roles))
	}

	// 3. Seed Starter Sewing Lines
	seedLines := []struct {
		id, name string
		ws       int
	}{
		{"LINE-01", "Sewing Line 01 (Trousers / Woven)", 42},
		{"LINE-02", "Sewing Line 02 (Shirts / Tops)", 38},
		{"LINE-03", "Sewing Line 03 (Denim / Heavy)", 45},
		{"LINE-04", "Sewing Line 04 (Knits / Fast-Track)", 32},
	}
	for i, ln := range seedLines {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_ln_%d", i), `
			INSERT INTO public.ob_lines_v70 (tenant_id, factory_id, line_id, name, workstation_count, default_working_hours, active)
			VALUES ($1, 'FAC-01', $2, $3, $4, 8.00, true)
			ON CONFLICT (tenant_id, factory_id, line_id) DO NOTHING`,
			tenant, ln.id, ln.name, ln.ws)
	}

	// 4. Seed Product Types
	seedProducts := []struct{ id, name string }{
		{"TROUSER_TAILORED", "Tailored Trouser / Chino"},
		{"DENIM_5POCKET", "5-Pocket Denim Jean"},
		{"WOVEN_SHIRT", "Woven Dress / Casual Shirt"},
		{"KNIT_TOP", "Knit T-Shirt / Polo"},
		{"OUTERWEAR_JACKET", "Outerwear / Jacket"},
		{"DRESS_SKIRT", "Dress / Skirt"},
	}
	for i, pt := range seedProducts {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_pt_%d", i), `
			INSERT INTO public.ob_product_types_v70 (tenant_id, factory_id, product_type_id, name, active)
			VALUES ($1, 'FAC-01', $2, $3, true)
			ON CONFLICT (tenant_id, factory_id, product_type_id) DO NOTHING`,
			tenant, pt.id, pt.name)
	}

	// 5. Seed Garment Sections
	for i, sec := range standardOBSections {
		secID := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(sec, " & ", "_"), " ", "_"))
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_sec_%d", i), `
			INSERT INTO public.ob_sections_v70 (tenant_id, factory_id, section_id, name, stage_order, active)
			VALUES ($1, 'FAC-01', $2, $3, $4, true)
			ON CONFLICT (tenant_id, factory_id, section_id) DO NOTHING`,
			tenant, secID, sec, sectionStageRank(sec))
	}

	// 6. Seed 21 Machine Types + 3 Manual Categories
	for i, mt := range standardIEMachineTypes {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_mt_%d", i), `
			INSERT INTO public.ob_machine_types_v70 (tenant_id, factory_id, machine_type_id, name, canonical_class, is_manual, active)
			VALUES ($1, 'FAC-01', $2, $2, $3, false, true)
			ON CONFLICT (tenant_id, factory_id, machine_type_id) DO NOTHING`,
			tenant, mt, canonicalMachineClassForIECode(mt))
	}
	for i, mt := range standardIEManualTypes {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_mmt_%d", i), `
			INSERT INTO public.ob_machine_types_v70 (tenant_id, factory_id, machine_type_id, name, canonical_class, is_manual, active)
			VALUES ($1, 'FAC-01', $2, $2, $3, true, true)
			ON CONFLICT (tenant_id, factory_id, machine_type_id) DO NOTHING`,
			tenant, mt, canonicalMachineClassForIECode(mt))
	}

	// 7. Seed IE Settings for FAC-01
	_ = execWithSavepointV70(ctx, tx, "sp_ob_v70_ieset", `
		INSERT INTO public.ob_ie_settings_v70 (
			tenant_id, factory_id, second_op_pct, third_op_pct, green_min_pct, amber_min_pct, default_eff_pct, min_steady_sam_minutes
		) VALUES ($1, 'FAC-01', 85.00, 75.00, 85.00, 60.00, 75.00, 60.00)
		ON CONFLICT (tenant_id, factory_id) DO NOTHING`, tenant)

	// 8. Seed Standard Garment Fault Types
	seedFaults := []struct {
		id, code, desc, sev string
	}{
		{"FLT-BROKEN-STITCH", "BS-01", "Broken Stitch", "MAJOR"},
		{"FLT-SKIP-STITCH", "SS-02", "Skipped Stitch", "MAJOR"},
		{"FLT-OPEN-SEAM", "OS-03", "Open Seam / Raw Edge", "CRITICAL"},
		{"FLT-PUCKERING", "PK-04", "Seam Puckering / Roping", "MINOR"},
		{"FLT-UNEVEN-STITCH", "US-05", "Uneven Topstitch / Margin", "MINOR"},
		{"FLT-SHADING", "SH-06", "Panel Shading / Wrong Left-Right Part", "CRITICAL"},
		{"FLT-STAIN-OIL", "SO-07", "Oil / Handling Stain", "MAJOR"},
		{"FLT-MEASUREMENT", "MS-08", "Out of Measurement Tolerance", "MAJOR"},
		{"FLT-UNCUT-THREAD", "UT-09", "Uncut Loose Thread", "MINOR"},
	}
	for i, flt := range seedFaults {
		_ = execWithSavepointV70(ctx, tx, fmt.Sprintf("sp_ob_v70_flt_%d", i), `
			INSERT INTO public.ob_fault_types_v70 (tenant_id, factory_id, fault_type_id, code, description, severity, applicable_operations, active)
			VALUES ($1, 'FAC-01', $2, $3, $4, $5, ARRAY['ALL']::text[], true)
			ON CONFLICT (tenant_id, factory_id, fault_type_id) DO NOTHING`,
			tenant, flt.id, flt.code, flt.desc, flt.sev)
	}

	obSeededTenantsV70.Store(tenant, true)
}

func normalizeFactoryIDV70(raw string) string {
	f := strings.ToUpper(strings.TrimSpace(raw))
	if f == "" {
		return "FAC-01"
	}
	return f
}
