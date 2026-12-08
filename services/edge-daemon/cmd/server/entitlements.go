// Author: Sunil Jain, CyberinQ LLC — Commercial module bundle entitlements (floor_rfid -> cutting_profit -> commercial -> enterprise).
package main

import (
	"net/http"
	"os"
	"sort"
	"strings"
)

type bundleEntitlement struct {
	Bundle         string              `json:"bundle"`
	EnabledModules []string            `json:"enabled_modules"`
	LockedModules  []string            `json:"locked_modules"`
	LockedRoutes   map[string]string   `json:"locked_routes"`
	BundleCatalog  map[string][]string `json:"bundle_catalog"`
	CanViewCosting bool                `json:"can_view_costing"`
	Operator       string              `json:"operator,omitempty"`
}

var bundleModuleSets = map[string][]string{
	"floor_rfid": {
		"mod_docs", "mod_setup", "mod_buyer", "mod_cutting_basic", "mod_sewing", "mod_quality",
	},
	"cutting_profit": {
		"mod_docs", "mod_setup", "mod_buyer", "mod_cutting_basic", "mod_sewing", "mod_quality",
		"mod_material", "mod_stores", "mod_cutting_sop2",
	},
	"commercial": {
		"mod_docs", "mod_setup", "mod_buyer", "mod_cutting_basic", "mod_sewing", "mod_quality",
		"mod_material", "mod_stores", "mod_cutting_sop2", "mod_costing",
	},
	"enterprise": {
		"mod_docs", "mod_setup", "mod_buyer", "mod_cutting_basic", "mod_sewing", "mod_quality",
		"mod_material", "mod_stores", "mod_cutting_sop2", "mod_costing",
		"mod_packing", "mod_intelligence", "mod_ceo",
	},
}

var routeModuleRequirements = map[string]struct {
	module string
	tier   string
}{
	"/material-planning":         {module: "mod_material", tier: "cutting_profit"},
	"/stores":                    {module: "mod_stores", tier: "cutting_profit"},
	"/cutting/sop2":              {module: "mod_cutting_sop2", tier: "cutting_profit"},
	"/costing":                   {module: "mod_costing", tier: "commercial"},
	"/packing":                   {module: "mod_packing", tier: "enterprise"},
	"/intelligence":              {module: "mod_intelligence", tier: "enterprise"},
	"/static/ceo_dashboard.html": {module: "mod_ceo", tier: "enterprise"},
}

func resolveEntitlements(bundleName, extraCSV string) bundleEntitlement {
	b := strings.ToLower(strings.TrimSpace(bundleName))
	if _, ok := bundleModuleSets[b]; !ok {
		b = "enterprise"
	}
	enabledSet := map[string]bool{}
	for _, m := range bundleModuleSets[b] {
		enabledSet[m] = true
	}
	for _, raw := range strings.Split(extraCSV, ",") {
		m := strings.ToLower(strings.TrimSpace(raw))
		if m != "" {
			enabledSet[m] = true
		}
	}

	allSet := map[string]bool{}
	for _, m := range bundleModuleSets["enterprise"] {
		allSet[m] = true
	}
	for m := range enabledSet {
		allSet[m] = true
	}

	var enabled, locked []string
	for m := range allSet {
		if enabledSet[m] {
			enabled = append(enabled, m)
		} else {
			locked = append(locked, m)
		}
	}
	sort.Strings(enabled)
	sort.Strings(locked)

	lockedRoutes := map[string]string{}
	for route, req := range routeModuleRequirements {
		if !enabledSet[req.module] {
			lockedRoutes[route] = req.tier
		}
	}

	return bundleEntitlement{
		Bundle:         b,
		EnabledModules: enabled,
		LockedModules:  locked,
		LockedRoutes:   lockedRoutes,
		BundleCatalog:  bundleModuleSets,
	}
}

func entitlementGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ent := resolveEntitlements(os.Getenv("AGIPAREL_BUNDLE"), os.Getenv("AGIPAREL_EXTRA_MODULES"))
		if tier, locked := ent.LockedRoutes[r.URL.Path]; locked {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusPaymentRequired)
			docJSON(w, http.StatusPaymentRequired, map[string]any{
				"error":         "MODULE_NOT_IN_ACTIVE_BUNDLE",
				"active_bundle": ent.Bundle,
				"required_tier": tier,
				"route":         r.URL.Path,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func registerEntitlementRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/rfid-tags", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/rfid_lifecycle.html", http.StatusFound)
	})
	mux.HandleFunc("/api/v1/entitlements", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "GET required", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		ent := resolveEntitlements(os.Getenv("AGIPAREL_BUNDLE"), os.Getenv("AGIPAREL_EXTRA_MODULES"))
		ent.CanViewCosting = isCEOOrApprover(r)
		ent.Operator = resolveOperatorID(r, "")
		docJSON(w, http.StatusOK, ent)
	})
}
