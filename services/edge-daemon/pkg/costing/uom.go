package costing

import (
	"fmt"
	"strings"
)

// UnitSystem represents a user/tenant regional display preference.
type UnitSystem string

const (
	UnitSystemSI  UnitSystem = "SI"
	UnitSystemFPS UnitSystem = "FPS"
)

type uomSpec struct {
	siBase string
	toSI   float64 // multiply raw quantity by toSI to obtain canonical SI quantity
}

// canonicalUOMs maps every accepted input UOM (SI, MKS, FPS, discrete) to its
// canonical internal base unit and exact conversion factor.
var canonicalUOMs = map[string]uomSpec{
	// Length -> M (meters)
	"M":  {siBase: "M", toSI: 1.0},
	"CM": {siBase: "M", toSI: 0.01},
	"MM": {siBase: "M", toSI: 0.001},
	"IN": {siBase: "M", toSI: 0.0254},
	"FT": {siBase: "M", toSI: 0.3048},
	"YD": {siBase: "M", toSI: 0.9144},

	// Mass -> KG (kilograms)
	"KG": {siBase: "KG", toSI: 1.0},
	"G":  {siBase: "KG", toSI: 0.001},
	"OZ": {siBase: "KG", toSI: 0.028349523125},
	"LB": {siBase: "KG", toSI: 0.45359237},

	// Area -> SQM (square meters)
	"SQM":  {siBase: "SQM", toSI: 1.0},
	"SQFT": {siBase: "SQM", toSI: 0.09290304},
	"SQYD": {siBase: "SQM", toSI: 0.83612736},

	// Discrete counts -> PCS
	"PCS":   {siBase: "PCS", toSI: 1.0},
	"DZ":    {siBase: "PCS", toSI: 12.0},
	"GROSS": {siBase: "PCS", toSI: 144.0},

	// Packaging units (discrete unless material master defines explicit yield)
	"CONE": {siBase: "CONE", toSI: 1.0},
	"SET":  {siBase: "SET", toSI: 1.0},
	"ROLL": {siBase: "ROLL", toSI: 1.0},
	"PAIR": {siBase: "PAIR", toSI: 1.0},
}

// IsValidUOM reports whether uom is a recognized SI, MKS, FPS, or discrete unit.
func IsValidUOM(uom string) bool {
	_, ok := canonicalUOMs[strings.ToUpper(strings.TrimSpace(uom))]
	return ok
}

// NormalizeToSI converts quantity, unit price, and available stock into canonical SI units
// while preserving monetary and balance invariants: (qty * k) * (price / k) == qty * price.
func NormalizeToSI(rawUOM string, qty, unitPrice, availStock float64) (siUOM string, siQty, siUnitPrice, siAvailStock float64, err error) {
	key := strings.ToUpper(strings.TrimSpace(rawUOM))
	spec, ok := canonicalUOMs[key]
	if !ok {
		return "", 0, 0, 0, fmt.Errorf("ERR_UNKNOWN_UOM: %q", rawUOM)
	}
	return spec.siBase, qty * spec.toSI, unitPrice / spec.toSI, availStock * spec.toSI, nil
}

// ConvertFromSI converts a canonical SI quantity into the requested display UOM
// within the same physical dimension.
func ConvertFromSI(siUOM, targetUOM string, siQty float64) (float64, error) {
	base := strings.ToUpper(strings.TrimSpace(siUOM))
	target := strings.ToUpper(strings.TrimSpace(targetUOM))
	spec, ok := canonicalUOMs[target]
	if !ok {
		return 0, fmt.Errorf("ERR_UNKNOWN_UOM: %q", targetUOM)
	}
	if spec.siBase != base {
		return 0, fmt.Errorf("ERR_INCOMPATIBLE_UOM_DIMENSION: %s -> %s", base, target)
	}
	return siQty / spec.toSI, nil
}
