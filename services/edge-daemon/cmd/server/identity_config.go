package main

import (
	"net/http"
	"os"
	"regexp"
	"strings"
)

var canonicalEntityIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)

type identityDefaults struct {
	IDPattern  string `json:"id_pattern"`
	OperatorID string `json:"operator_id"`
	ReaderID   string `json:"reader_id"`
	MachineID  string `json:"machine_id"`
	StationID  string `json:"station_id"`
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func configuredIdentityDefaults() identityDefaults {
	return identityDefaults{
		IDPattern:  `^[A-Za-z0-9_-]{2,64}$`,
		OperatorID: envOrDefault("AGIPAREL_OPERATOR_ID", envOrDefault("AGIPAREL_OPERATOR_USER", "OP-DEV-001")),
		ReaderID:   envOrDefault("AGIPAREL_READER_ID", "RDR-CUT-01"),
		MachineID:  envOrDefault("AGIPAREL_MACHINE_ID", "MCH-SEW-01"),
		StationID:  envOrDefault("AGIPAREL_STATION_ID", "STN-01"),
	}
}

func validCanonicalID(v string) bool {
	return canonicalEntityIDRe.MatchString(strings.TrimSpace(v))
}

// resolveOperatorID provides one consistent operator_id resolution order across all handlers.
func resolveOperatorID(r *http.Request, fallback string) string {
	if v := strings.TrimSpace(fallback); v != "" {
		return v
	}
	if r != nil {
		if v := strings.TrimSpace(r.Header.Get("X-Agiparel-Operator")); v != "" {
			return v
		}
		if u, _, ok := r.BasicAuth(); ok && strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
	}
	return configuredIdentityDefaults().OperatorID
}
