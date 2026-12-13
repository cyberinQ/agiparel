// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin PRD v70: 5-Role RBAC, Multi-Factory Scoping, Strict Separation of Duties,
// In-App Notifications, and Append-Only Immutable Audit Trail.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	OBRoleIE                = "IE"
	OBRoleProductionManager = "PRODUCTION_MANAGER"
	OBRoleViewer            = "VIEWER"
	OBRoleSystemAdmin       = "SYSTEM_ADMIN"
	OBRoleCutting           = "CUTTING"
)

var validOBRolesV70 = map[string]bool{
	OBRoleIE:                true,
	OBRoleProductionManager: true,
	OBRoleViewer:            true,
	OBRoleSystemAdmin:       true,
	OBRoleCutting:           true,
}

type obUserPrincipalV70 struct {
	UserID            string   `json:"user_id"`
	Username          string   `json:"username"`
	DisplayName       string   `json:"display_name"`
	Email             string   `json:"email,omitempty"`
	Roles             []string `json:"roles"`
	AllowedFactoryIDs []string `json:"allowed_factory_ids"`
	Active            bool     `json:"active"`
	ExplicitRecord    bool     `json:"explicit_record"`
}

func (p obUserPrincipalV70) HasRole(role string) bool {
	target := strings.ToUpper(strings.TrimSpace(role))
	for _, r := range p.Roles {
		if strings.EqualFold(strings.TrimSpace(r), target) {
			return true
		}
	}
	return false
}

// PRD p. 3: Only Industrial Engineer (IE) creates, edits, submits, or proposes changes on bulletins.
// Production Manager, Viewer, System Admin, and Cutting Dept cannot edit bulletin content.
func (p obUserPrincipalV70) CanEditBulletin() bool {
	return p.Active && p.HasRole(OBRoleIE)
}

// PRD p. 3: Only Production Manager reviews and approves or rejects bulletins and changes.
func (p obUserPrincipalV70) CanApproveBulletin(r *http.Request) bool {
	return p.Active && p.HasRole(OBRoleProductionManager) && isCEOOrApprover(r)
}

// PRD p. 3: IE manages master data except tags (Cutting) and users/factories (System Admin).
func (p obUserPrincipalV70) CanManageIEMasters() bool {
	return p.Active && p.HasRole(OBRoleIE)
}

func (p obUserPrincipalV70) CanManageUsersAndFactories() bool {
	return p.Active && p.HasRole(OBRoleSystemAdmin)
}

func (p obUserPrincipalV70) CanMapCuttingTags() bool {
	return p.Active && (p.HasRole(OBRoleCutting) || p.HasRole(OBRoleIE))
}

// Viewer-only users can only view/print APPROVED/IN_PRODUCTION/COMPLETED bulletins, Line Calendar, and Live Production.
func (p obUserPrincipalV70) IsViewerRestricted() bool {
	return !p.HasRole(OBRoleIE) && !p.HasRole(OBRoleProductionManager)
}

func (p obUserPrincipalV70) HasFactoryAccess(factoryID string) bool {
	if !p.Active {
		return false
	}
	fid := normalizeFactoryIDV70(factoryID)
	if len(p.AllowedFactoryIDs) == 0 {
		return fid == "FAC-01"
	}
	for _, allowed := range p.AllowedFactoryIDs {
		a := strings.ToUpper(strings.TrimSpace(allowed))
		if a == "*" || a == "ALL" || a == fid {
			return true
		}
	}
	return false
}

func normalizeOBRolesV70(raw []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		u := strings.ToUpper(strings.TrimSpace(r))
		if u == "PM" || u == "MANAGER" || u == "APPROVER" {
			u = OBRoleProductionManager
		} else if u == "ADMIN" {
			u = OBRoleSystemAdmin
		} else if u == "CUTTING_DEPT" {
			u = OBRoleCutting
		}
		if validOBRolesV70[u] && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func resolveRequestedFactoryIDV70(r *http.Request, bodyFactoryID string) string {
	if strings.TrimSpace(bodyFactoryID) != "" {
		return normalizeFactoryIDV70(bodyFactoryID)
	}
	if r != nil {
		if q := strings.TrimSpace(r.URL.Query().Get("factory_id")); q != "" {
			return normalizeFactoryIDV70(q)
		}
		if h := strings.TrimSpace(r.Header.Get("X-OB-Factory")); h != "" {
			return normalizeFactoryIDV70(h)
		}
	}
	return "FAC-01"
}

func resolveOBActorIDFromRequestV70(r *http.Request, fallback string) string {
	if r != nil {
		if v := strings.TrimSpace(r.Header.Get("X-OB-User")); v != "" {
			return v
		}
		if v := strings.TrimSpace(r.Header.Get("X-Agiparel-Operator")); v != "" {
			return v
		}
		if u, _, ok := r.BasicAuth(); ok && strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
		if q := strings.TrimSpace(r.URL.Query().Get("actor_id")); q != "" {
			return q
		}
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	return resolveOperatorID(r, "dev1")
}

func resolveOBUserPrincipalV70(ctx context.Context, tx *sql.Tx, r *http.Request, tenant, fallbackActor string) obUserPrincipalV70 {
	ensureOBSchemaAndSeedV70(ctx, tx, tenant)
	userID := resolveOBActorIDFromRequestV70(r, fallbackActor)

	var p obUserPrincipalV70
	p.UserID = userID
	p.Username = userID
	p.DisplayName = userID
	p.Active = true

	if tx != nil {
		if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_ob_resolve_user_v70"); spErr == nil {
			var rolesCSV, facCSV string
			err := tx.QueryRowContext(ctx, `
				SELECT user_id, username, display_name, email,
				       array_to_string(roles, ','), array_to_string(allowed_factory_ids, ','), active
				FROM public.ob_users_v70
				WHERE tenant_id=$1 AND LOWER(user_id)=LOWER($2)
				LIMIT 1`, tenant, userID).Scan(
				&p.UserID, &p.Username, &p.DisplayName, &p.Email, &rolesCSV, &facCSV, &p.Active,
			)
			if err == nil {
				_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ob_resolve_user_v70")
				p.Roles = normalizeOBRolesV70(parseOBMasterTextArray(rolesCSV))
				p.AllowedFactoryIDs = parseOBMasterTextArray(facCSV)
				if len(p.AllowedFactoryIDs) == 0 {
					p.AllowedFactoryIDs = []string{"FAC-01"}
				}
				p.ExplicitRecord = true
				return p
			}
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_ob_resolve_user_v70")
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ob_resolve_user_v70")
		}
	}

	// Optional header role override for test harnesses or external SSO gateway headers
	if r != nil {
		if hdrRoles := strings.TrimSpace(r.Header.Get("X-OB-Roles")); hdrRoles != "" {
			parsed := normalizeOBRolesV70(strings.Split(hdrRoles, ","))
			if len(parsed) > 0 {
				p.Roles = parsed
				p.AllowedFactoryIDs = []string{"FAC-01"}
				return p
			}
		}
	}

	editor := strings.TrimSpace(os.Getenv("AGIPAREL_EDITOR_USER"))
	if editor != "" && strings.EqualFold(userID, editor) {
		p.Roles = []string{OBRoleIE, OBRoleViewer}
	} else {
		p.Roles = []string{OBRoleIE, OBRoleProductionManager, OBRoleSystemAdmin, OBRoleCutting, OBRoleViewer}
	}
	p.AllowedFactoryIDs = []string{"FAC-01"}
	return p
}

// checkOBSeparationOfDutiesV70 enforces PRD p. 3:
// "A user may hold more than one role, for example IE and Viewer, or IE and Production Manager
// in a smaller factory, except that a user can never approve a bulletin or change that they submitted themselves."
func checkOBSeparationOfDutiesV70(approverID, preparedBy, proposedBy, currentStatus string) error {
	approver := strings.TrimSpace(approverID)
	if approver == "" {
		return fmt.Errorf("ERR_ACTOR_REQUIRED: approver identity is required")
	}
	// If approving a proposed change revision, check proposed_by first (falling back to prepared_by).
	submitter := strings.TrimSpace(preparedBy)
	if strings.EqualFold(strings.TrimSpace(currentStatus), "CHANGE_FOR_APPROVAL") && strings.TrimSpace(proposedBy) != "" {
		submitter = strings.TrimSpace(proposedBy)
	}
	if submitter != "" && strings.EqualFold(approver, submitter) {
		return fmt.Errorf(
			"ERR_SELF_APPROVAL_FORBIDDEN: user %q cannot approve a bulletin or change submitted by %q (Separation of Duties)",
			approver, submitter,
		)
	}
	return nil
}

type obAuditEntryV70 struct {
	ID         string          `json:"id"`
	FactoryID  string          `json:"factory_id"`
	BulletinID string          `json:"bulletin_id,omitempty"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Action     string          `json:"action"`
	ActorID    string          `json:"actor_id"`
	ActorRoles []string        `json:"actor_roles"`
	OldValue   json.RawMessage `json:"old_value"`
	NewValue   json.RawMessage `json:"new_value"`
	Comment    string          `json:"comment,omitempty"`
	RecordedAt string          `json:"recorded_at"`
}

func appendOBAuditTrailTxV70(
	ctx context.Context,
	tx *sql.Tx,
	tenant, factoryID, bulletinID, entityType, entityID, action, actorID string,
	actorRoles []string,
	oldVal, newVal any,
	comment string,
) {
	if tx == nil {
		return
	}
	fid := normalizeFactoryIDV70(factoryID)
	oldBytes := []byte("{}")
	if oldVal != nil {
		if b, err := json.Marshal(oldVal); err == nil && json.Valid(b) {
			oldBytes = b
		}
	}
	newBytes := []byte("{}")
	if newVal != nil {
		if b, err := json.Marshal(newVal); err == nil && json.Valid(b) {
			newBytes = b
		}
	}
	var bulUUID any
	if cutDraftUUID.MatchString(strings.TrimSpace(bulletinID)) {
		bulUUID = strings.TrimSpace(bulletinID)
	}
	if strings.TrimSpace(actorID) == "" {
		actorID = "system"
	}
	_ = execWithSavepointV70(ctx, tx, "sp_ob_audit_v70", `
		INSERT INTO public.ob_audit_trail_v70 (
			tenant_id, factory_id, bulletin_id, entity_type, entity_id,
			action, actor_id, actor_roles, old_value, new_value, comment, recorded_at
		) VALUES (
			$1, $2, $3::uuid, $4, $5,
			$6, $7, $8::text[], $9::jsonb, $10::jsonb, $11, clock_timestamp()
		)`,
		tenant, fid, bulUUID, strings.ToUpper(strings.TrimSpace(entityType)), strings.TrimSpace(entityID),
		strings.ToUpper(strings.TrimSpace(action)), strings.TrimSpace(actorID), pgTextArrayLiteral(actorRoles),
		string(oldBytes), string(newBytes), strings.TrimSpace(comment),
	)
}

func createOBNotificationTxV70(
	ctx context.Context,
	tx *sql.Tx,
	tenant, factoryID, recipientRole, recipientUserID, category, severity, bulletinID, title, message string,
) {
	if tx == nil {
		return
	}
	fid := normalizeFactoryIDV70(factoryID)
	var bulUUID any
	if cutDraftUUID.MatchString(strings.TrimSpace(bulletinID)) {
		bulUUID = strings.TrimSpace(bulletinID)
	}
	if severity == "" {
		severity = "INFO"
	}
	_ = execWithSavepointV70(ctx, tx, "sp_ob_notif_v70", `
		INSERT INTO public.ob_notifications_v70 (
			tenant_id, factory_id, recipient_role, recipient_user_id,
			category, severity, bulletin_id, title, message, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7::uuid, $8, $9, clock_timestamp()
		)`,
		tenant, fid, strings.ToUpper(strings.TrimSpace(recipientRole)), strings.TrimSpace(recipientUserID),
		strings.ToUpper(strings.TrimSpace(category)), strings.ToUpper(strings.TrimSpace(severity)),
		bulUUID, strings.TrimSpace(title), strings.TrimSpace(message),
	)
}

// GET /api/v1/ob/session
func (s *EdgeServer) handleOBSessionV70(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	p := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	factoryID := resolveRequestedFactoryIDV70(r, "")
	_ = tx.Commit()

	docJSON(w, http.StatusOK, map[string]any{
		"user":                  p,
		"factory_id":            factoryID,
		"has_factory_access":    p.HasFactoryAccess(factoryID),
		"can_edit_bulletin":     p.CanEditBulletin(),
		"can_approve_bulletin":  p.CanApproveBulletin(r),
		"can_manage_ie_masters": p.CanManageIEMasters(),
		"can_manage_users":      p.CanManageUsersAndFactories(),
		"can_map_cutting_tags":  p.CanMapCuttingTags(),
		"is_viewer_restricted":  p.IsViewerRestricted(),
		"available_prd_roles":   []string{OBRoleIE, OBRoleProductionManager, OBRoleViewer, OBRoleSystemAdmin, OBRoleCutting},
		"separation_of_duties":  "STRICT_NO_SELF_APPROVAL",
	})
}

// GET, POST, PATCH /api/v1/ob/users (System Admin manages accounts, multi-roles, and allowed factories; soft-deactivate only)
func (s *EdgeServer) handleOBUsersV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	if !caller.Active {
		http.Error(w, "ERR_USER_INACTIVE: caller account is deactivated", http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodGet:
		includeInactive := strings.EqualFold(r.URL.Query().Get("include_inactive"), "true")
		rows, qErr := tx.QueryContext(ctx, `
			SELECT user_id, username, display_name, email,
			       array_to_string(roles, ','), array_to_string(allowed_factory_ids, ','), active
			FROM public.ob_users_v70
			WHERE tenant_id=$1 AND ($2 OR active=true)
			ORDER BY user_id ASC`, tenant, includeInactive)
		if qErr != nil {
			http.Error(w, "Failed to query OB users", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		users := make([]obUserPrincipalV70, 0)
		for rows.Next() {
			var u obUserPrincipalV70
			var rolesCSV, facCSV string
			if rows.Scan(&u.UserID, &u.Username, &u.DisplayName, &u.Email, &rolesCSV, &facCSV, &u.Active) == nil {
				u.Roles = normalizeOBRolesV70(parseOBMasterTextArray(rolesCSV))
				u.AllowedFactoryIDs = parseOBMasterTextArray(facCSV)
				u.ExplicitRecord = true
				users = append(users, u)
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(users), "users": users})

	case http.MethodPost:
		if !caller.CanManageUsersAndFactories() {
			http.Error(w, "ERR_RBAC_FORBIDDEN: Only SYSTEM_ADMIN can create or update user accounts and roles.", http.StatusForbidden)
			return
		}
		var req struct {
			UserID            string   `json:"user_id"`
			Username          string   `json:"username"`
			DisplayName       string   `json:"display_name"`
			Email             string   `json:"email"`
			Roles             []string `json:"roles"`
			AllowedFactoryIDs []string `json:"allowed_factory_ids"`
			Active            *bool    `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		uid := strings.TrimSpace(req.UserID)
		if uid == "" {
			uid = strings.TrimSpace(req.Username)
		}
		if uid == "" {
			http.Error(w, "user_id is required", http.StatusBadRequest)
			return
		}
		roles := normalizeOBRolesV70(req.Roles)
		if len(roles) == 0 {
			http.Error(w, "At least one valid PRD role (IE, PRODUCTION_MANAGER, VIEWER, SYSTEM_ADMIN, CUTTING) is required", http.StatusBadRequest)
			return
		}
		facs := make([]string, 0, len(req.AllowedFactoryIDs))
		for _, f := range req.AllowedFactoryIDs {
			if nf := normalizeFactoryIDV70(f); nf != "" {
				facs = append(facs, nf)
			}
		}
		if len(facs) == 0 {
			facs = []string{"FAC-01"}
		}
		uname := strings.TrimSpace(req.Username)
		if uname == "" {
			uname = uid
		}
		dname := strings.TrimSpace(req.DisplayName)
		if dname == "" {
			dname = uname
		}
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.ob_users_v70 (
				tenant_id, user_id, username, display_name, email, roles, allowed_factory_ids, active, updated_by, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6::text[], $7::text[], $8, $9, clock_timestamp())
			ON CONFLICT (tenant_id, user_id) DO UPDATE SET
				username = EXCLUDED.username,
				display_name = EXCLUDED.display_name,
				email = EXCLUDED.email,
				roles = EXCLUDED.roles,
				allowed_factory_ids = EXCLUDED.allowed_factory_ids,
				active = EXCLUDED.active,
				updated_by = EXCLUDED.updated_by,
				updated_at = clock_timestamp()`,
			tenant, uid, uname, dname, strings.TrimSpace(req.Email),
			pgTextArrayLiteral(roles), pgTextArrayLiteral(facs), active, caller.UserID); err != nil {
			http.Error(w, "Failed to upsert user account", http.StatusServiceUnavailable)
			return
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, facs[0], "", "USER", uid, "EDIT", caller.UserID, caller.Roles, nil, map[string]any{
			"user_id": uid, "roles": roles, "allowed_factory_ids": facs, "active": active,
		}, "User account/roles updated by System Admin")
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "user_id": uid, "roles": roles, "allowed_factory_ids": facs, "active": active})

	case http.MethodPatch:
		if !caller.CanManageUsersAndFactories() {
			http.Error(w, "ERR_RBAC_FORBIDDEN: Only SYSTEM_ADMIN can deactivate or reactivate user accounts.", http.StatusForbidden)
			return
		}
		var req struct {
			UserID string `json:"user_id"`
			Active bool   `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.UserID) == "" {
			http.Error(w, "user_id is required", http.StatusBadRequest)
			return
		}
		uid := strings.TrimSpace(req.UserID)
		if _, err := tx.ExecContext(ctx, `
			UPDATE public.ob_users_v70
			SET active=$3, updated_by=$4, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND LOWER(user_id)=LOWER($2)`,
			tenant, uid, req.Active, caller.UserID); err != nil {
			http.Error(w, "Failed to update user status", http.StatusServiceUnavailable)
			return
		}
		act := "EDIT"
		if !req.Active {
			act = "DEACTIVATE"
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, "FAC-01", "", "USER", uid, act, caller.UserID, caller.Roles, nil, map[string]any{"active": req.Active}, "")
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "updated", "user_id": uid, "active": req.Active})

	case http.MethodDelete:
		http.Error(w, "ERR_HARD_DELETE_FORBIDDEN: User records are soft-deactivated via PATCH (active=false) to preserve audit history.", http.StatusMethodNotAllowed)

	default:
		w.Header().Set("Allow", "GET, POST, PATCH")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// GET /api/v1/ob/audit
func (s *EdgeServer) handleOBAuditTrailV70(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed (audit trail is append-only)", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}
	bulletinID := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
	entityType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("entity_type")))

	var bulUUID any
	if cutDraftUUID.MatchString(bulletinID) {
		bulUUID = bulletinID
	}

	rows, qErr := tx.QueryContext(ctx, `
		SELECT id::text, factory_id, COALESCE(bulletin_id::text, ''), entity_type, entity_id,
		       action, actor_id, array_to_string(actor_roles, ','), old_value, new_value, comment, recorded_at
		FROM public.ob_audit_trail_v70
		WHERE tenant_id=$1
		  AND factory_id=$2
		  AND ($3::uuid IS NULL OR bulletin_id=$3::uuid)
		  AND ($4='' OR entity_type=$4)
		ORDER BY recorded_at DESC
		LIMIT 200`, tenant, factoryID, bulUUID, entityType)
	if qErr != nil {
		http.Error(w, "Failed to query OB audit trail", http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()

	entries := make([]obAuditEntryV70, 0)
	for rows.Next() {
		var e obAuditEntryV70
		var rolesCSV string
		var oldRaw, newRaw []byte
		var recAt time.Time
		if rows.Scan(&e.ID, &e.FactoryID, &e.BulletinID, &e.EntityType, &e.EntityID,
			&e.Action, &e.ActorID, &rolesCSV, &oldRaw, &newRaw, &e.Comment, &recAt) == nil {
			e.ActorRoles = parseOBMasterTextArray(rolesCSV)
			e.OldValue = json.RawMessage(oldRaw)
			e.NewValue = json.RawMessage(newRaw)
			e.RecordedAt = recAt.UTC().Format(time.RFC3339)
			entries = append(entries, e)
		}
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{"count": len(entries), "factory_id": factoryID, "entries": entries})
}

// GET, PATCH /api/v1/ob/notifications
func (s *EdgeServer) handleOBNotificationsV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodGet:
		unreadOnly := strings.EqualFold(r.URL.Query().Get("unread_only"), "true")
		roleFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("role")))
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, factory_id, recipient_role, recipient_user_id, category, severity,
			       COALESCE(bulletin_id::text, ''), title, message, read_at, created_at
			FROM public.ob_notifications_v70
			WHERE tenant_id=$1
			  AND factory_id=$2
			  AND ($3=false OR read_at IS NULL)
			  AND ($4='' OR recipient_role=$4)
			ORDER BY created_at DESC
			LIMIT 100`, tenant, factoryID, unreadOnly, roleFilter)
		if qErr != nil {
			http.Error(w, "Failed to query notifications", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		unreadCount := 0
		for rows.Next() {
			var id, fid, rRole, rUser, cat, sev, bulID, title, msg string
			var readAt sql.NullTime
			var createdAt time.Time
			if rows.Scan(&id, &fid, &rRole, &rUser, &cat, &sev, &bulID, &title, &msg, &readAt, &createdAt) == nil {
				// Filter to caller's roles or direct user_id unless System Admin
				if !caller.HasRole(OBRoleSystemAdmin) && !caller.HasRole(rRole) && rUser != "" && !strings.EqualFold(rUser, caller.UserID) {
					continue
				}
				var readStr any
				if readAt.Valid {
					readStr = readAt.Time.UTC().Format(time.RFC3339)
				} else {
					unreadCount++
				}
				out = append(out, map[string]any{
					"id":                id,
					"factory_id":        fid,
					"recipient_role":    rRole,
					"recipient_user_id": rUser,
					"category":          cat,
					"severity":          sev,
					"bulletin_id":       bulID,
					"title":             title,
					"message":           msg,
					"read_at":           readStr,
					"created_at":        createdAt.UTC().Format(time.RFC3339),
					"created_display":   createdAt.UTC().Format("02-01-2006 15:04"),
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(out), "unread_count": unreadCount, "notifications": out})

	case http.MethodPatch:
		var req struct {
			ID      string `json:"id"`
			MarkAll bool   `json:"mark_all"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if req.MarkAll {
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.ob_notifications_v70
				SET read_at = clock_timestamp()
				WHERE tenant_id=$1 AND factory_id=$2 AND read_at IS NULL`, tenant, factoryID)
		} else if cutDraftUUID.MatchString(strings.TrimSpace(req.ID)) {
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.ob_notifications_v70
				SET read_at = clock_timestamp()
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, strings.TrimSpace(req.ID))
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "marked_read"})

	default:
		w.Header().Set("Allow", "GET, PATCH")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
