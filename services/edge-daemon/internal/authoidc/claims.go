// Author: Sunil Jain, CyberinQ LLC
// Package authoidc provides the canonical OIDC claims and 5-role PRD RBAC mapper
// for Authentik (acting as the multi-tenant BYO-IdP broker).
package authoidc

import (
	"errors"
	"strings"
)

// Canonical PRD roles enforced across AgiParel modules.
const (
	RoleIE                = "IE"
	RoleProductionManager = "PRODUCTION_MANAGER"
	RoleViewer            = "VIEWER"
	RoleSystemAdmin       = "SYSTEM_ADMIN"
	RoleCutting           = "CUTTING"
)

// Principal is the authenticated caller derived from a verified OIDC JWT.
type Principal struct {
	Subject    string   `json:"sub"`
	Email      string   `json:"email"`
	TenantID   string   `json:"tenant_id"`
	FactoryIDs []string `json:"factory_ids"`
	Roles      []string `json:"roles"`
}

// RawClaims mirrors the OIDC token claims issued by Authentik (including federated Entra/Okta/Google users).
type RawClaims struct {
	Sub        string   `json:"sub"`
	Email      string   `json:"email"`
	TenantID   string   `json:"tenant_id"`
	FactoryIDs []string `json:"factory_ids"`
	Groups     []string `json:"groups"`
}

// MapClaimsToPrincipal validates required identity fields and maps IdP group names
// strictly onto the 5 canonical PRD roles. Unknown groups never elevate privilege.
func MapClaimsToPrincipal(c RawClaims) (Principal, error) {
	sub := strings.TrimSpace(c.Sub)
	if sub == "" {
		return Principal{}, errors.New("ERR_OIDC_MISSING_SUB")
	}
	tenant := strings.TrimSpace(c.TenantID)
	if tenant == "" {
		return Principal{}, errors.New("ERR_OIDC_MISSING_TENANT")
	}

	roleSet := make(map[string]bool)
	for _, g := range c.Groups {
		if r, ok := normalizeGroupToRole(g); ok {
			roleSet[r] = true
		}
	}
	// Self-registered accounts with no assigned group default strictly to VIEWER.
	if len(roleSet) == 0 {
		roleSet[RoleViewer] = true
	}

	roles := make([]string, 0, len(roleSet))
	for _, r := range []string{RoleIE, RoleProductionManager, RoleViewer, RoleSystemAdmin, RoleCutting} {
		if roleSet[r] {
			roles = append(roles, r)
		}
	}

	factories := make([]string, 0, len(c.FactoryIDs))
	seenFac := make(map[string]bool)
	for _, f := range c.FactoryIDs {
		f = strings.TrimSpace(strings.ToUpper(f))
		if f != "" && !seenFac[f] {
			seenFac[f] = true
			factories = append(factories, f)
		}
	}

	return Principal{
		Subject:    sub,
		Email:      strings.TrimSpace(strings.ToLower(c.Email)),
		TenantID:   tenant,
		FactoryIDs: factories,
		Roles:      roles,
	}, nil
}

func normalizeGroupToRole(group string) (string, bool) {
	g := strings.ToUpper(strings.TrimSpace(group))
	// Support optional "agiparel:" or "agiparel_" tenant-prefixed IdP groups.
	g = strings.TrimPrefix(g, "AGIPAREL:")
	g = strings.TrimPrefix(g, "AGIPAREL_")
	switch g {
	case "IE", "INDUSTRIAL_ENGINEER":
		return RoleIE, true
	case "PRODUCTION_MANAGER", "PM", "APPROVER", "CEO":
		return RoleProductionManager, true
	case "VIEWER", "READ_ONLY", "SUPERVISOR_VIEW":
		return RoleViewer, true
	case "SYSTEM_ADMIN", "SYSADMIN", "ADMIN", "IT_ADMIN":
		return RoleSystemAdmin, true
	case "CUTTING", "CUTTING_DEPT":
		return RoleCutting, true
	default:
		return "", false
	}
}

// HasRole reports whether the principal carries the given PRD role.
func (p Principal) HasRole(role string) bool {
	want := strings.ToUpper(strings.TrimSpace(role))
	for _, r := range p.Roles {
		if r == want {
			return true
		}
	}
	return false
}

// HasFactoryAccess reports whether the principal is allowed to access factoryID.
// A wildcard "*" grant is honored only for SYSTEM_ADMIN.
func (p Principal) HasFactoryAccess(factoryID string) bool {
	want := strings.ToUpper(strings.TrimSpace(factoryID))
	if want == "" {
		return false
	}
	for _, f := range p.FactoryIDs {
		if f == want {
			return true
		}
		if f == "*" && p.HasRole(RoleSystemAdmin) {
			return true
		}
	}
	return false
}

// CanApproveOB enforces role AND separation of duties (cannot approve own submission).
func (p Principal) CanApproveOB(preparedBy string) bool {
	if !p.HasRole(RoleProductionManager) {
		return false
	}
	prep := strings.TrimSpace(strings.ToLower(preparedBy))
	if prep == "" {
		return false
	}
	if prep == strings.ToLower(p.Subject) || (p.Email != "" && prep == p.Email) {
		return false
	}
	return true
}
