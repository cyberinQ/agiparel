// Author: Sunil Jain, CyberinQ LLC
// Gate 06.5-C2: conservative, page-anchored recognition of colorway/material
// BOM tables in buyer tech packs. These are evidence hints.
// No guessed consumption, UOM, buyer approval, or factory stock authority.
package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type buyerBOMHint struct {
	Component     string `json:"component"`
	MaterialLabel string `json:"material_label"`
	ReferenceNo   string `json:"reference_no,omitempty"`
	Colorways     string `json:"colorways,omitempty"`
	Placement     string `json:"placement,omitempty"`
	SuggestedCode string `json:"suggested_code,omitempty"`
	Category      string `json:"category"`
	Section       string `json:"section"`
	RawQuantity   string `json:"raw_quantity,omitempty"`
	UnitCost      string `json:"unit_cost,omitempty"`
	UnitCostNote  string `json:"unit_cost_note,omitempty"`
	QuantityState string `json:"quantity_state"`
	SourceOrdinal int    `json:"source_ordinal"`
	Page          int    `json:"page"`
	Hint          string `json:"hint"`
}
type buyerBOMCoverage struct {
	BOMPages                   int      `json:"bom_pages"`
	MaterialRows               int      `json:"material_rows"`
	WithoutVerifiedConsumption int      `json:"without_verified_consumption"`
	Sections                   []string `json:"sections"`
	Classification             string   `json:"classification"`
}

var (
	bomQuantityText     = regexp.MustCompile(`^\d{1,6}(?:\.\d{1,3})?$`)
	bomNumberedMaterial = regexp.MustCompile(`^([0-9]{4,8})(?:[-\s]|$)`)
	bomAlphaCode        = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_./-]{2,31})`)
	bomPageSection      = regexp.MustCompile(`(?i)^\s*Section:\s*([^\n]+?)\s{3,}`)
	bomPrintedCostRe    = regexp.MustCompile(`(?i)\$\s*([0-9]+(?:\.[0-9]{1,5})?)(?:\s*/\s*(DZ|DOZ|DOZEN|GROSS|GR|1000|100|PC|PCS|EA|EACH|YD|YDS|M|MTR|METER|CONE|SET))?`)
)

// extractPrintedBOMUnitCost parses an explicit per-unit cost printed inside a Tech Pack or PO BOM line
// (e.g. "$0.076", "$0.39/DZ" -> $0.0325/pc, "$14.40/GROSS" -> $0.10/pc, "$2.45/YD").
func extractPrintedBOMUnitCost(text, sourceLabel string) (string, string) {
	m := bomPrintedCostRe.FindStringSubmatch(text)
	if len(m) < 2 {
		return "", ""
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 || v > 100000 {
		return "", ""
	}
	unit := ""
	if len(m) >= 3 {
		unit = strings.ToUpper(strings.TrimSpace(m[2]))
	}
	rawToken := "$" + m[1]
	if unit != "" {
		rawToken += "/" + unit
	}
	perUnit := v
	conv := ""
	switch unit {
	case "DZ", "DOZ", "DOZEN":
		perUnit = v / 12.0
		conv = fmt.Sprintf(" = $%.4f/pc", perUnit)
	case "GROSS", "GR":
		perUnit = v / 144.0
		conv = fmt.Sprintf(" = $%.4f/pc", perUnit)
	case "1000":
		perUnit = v / 1000.0
		conv = fmt.Sprintf(" = $%.4f/pc", perUnit)
	case "100":
		perUnit = v / 100.0
		conv = fmt.Sprintf(" = $%.4f/pc", perUnit)
	}
	formatted := strconv.FormatFloat(perUnit, 'f', 4, 64)
	formatted = strings.TrimRight(strings.TrimRight(formatted, "0"), ".")
	if sourceLabel == "" {
		sourceLabel = "Document"
	}
	return formatted, fmt.Sprintf("From %s (%s%s) — edit anytime to override", sourceLabel, rawToken, conv)
}

func bomPageNumber(locator json.RawMessage) int {
	var x struct {
		Page int `json:"page"`
	}
	if json.Unmarshal(locator, &x) != nil {
		return 0
	}
	return x.Page
}
func bomRegion(s string, start, end int) string {
	if start < 0 || start >= len(s) {
		return ""
	}
	if end < start || end > len(s) {
		end = len(s)
	}
	return strings.TrimSpace(s[start:end])
}
func bomSectionKind(section string) string {
	s := strings.ToUpper(section)
	switch {
	case strings.Contains(s, "FABRIC"), strings.Contains(s, "LINING"), strings.Contains(s, "POCKETING"):
		return "FABRIC"
	case strings.Contains(s, "TRIM"), strings.Contains(s, "PACK"), strings.Contains(s, "LABEL"), strings.Contains(s, "ACCESSOR"):
		return "TRIM"
	default:
		return ""
	}
}
func bomSection(line string) string {
	m := bomPageSection.FindStringSubmatch(line)
	if len(m) != 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}
func bomHeaderOffsets(line string) (int, int, int, int, int, int, int, bool) {
	lower := strings.ToLower(line)
	comp := strings.Index(lower, "component or")
	material := strings.Index(lower, "material")
	placement := strings.Index(lower, "placement")
	quantity := strings.Index(lower, "quantity")
	comments := strings.Index(lower, "comments")
	refNo := strings.Index(lower, "reference no")
	designer := strings.Index(lower, "designer name")
	ok := comp >= 0 && material > comp && placement > material && quantity > placement && comments > quantity && comments-quantity >= 9
	return comp, material, placement, quantity, comments, refNo, designer, ok
}
func bomSuggestedCode(label, refNo string) string {
	if x := bomNumberedMaterial.FindStringSubmatch(label); len(x) == 2 {
		return x[1]
	}
	if r := strings.Fields(refNo); len(r) > 0 {
		if x := bomAlphaCode.FindStringSubmatch(r[0]); len(x) == 2 {
			return strings.TrimRight(x[1], "-_./")
		}
	}
	if x := bomAlphaCode.FindStringSubmatch(label); len(x) == 2 {
		return strings.TrimRight(x[1], "-_./")
	}
	return ""
}
func bomTrimSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
func bomReason(raw string) (string, string) {
	if raw == "" {
		return "UNKNOWN", "Quantity absent. Verify per-garment consumption and unit from an authoritative BOM or marker."
	}
	if !bomQuantityText.MatchString(raw) {
		return "INVALID", "Printed quantity is not a validated per-garment usage rate; review the original page."
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return "INVALID", "Quantity requires manual review."
	}
	if n == 0 {
		return "ZERO_UNVERIFIED", "Printed 0.000 is not proof of zero fabric usage. Obtain measured per-garment consumption and unit."
	}
	return "SOURCE_QUANTITY_UNVERIFIED", "Printed quantity has no verified usage unit or basis. Confirm per-garment rate and unit before staging."
}

type bomSourceChunk struct {
	Offset  int
	Ordinal int
}
type bomSourcePage struct {
	Page   int
	Text   string
	Chunks []bomSourceChunk
}

func bomPages(segments []buyerEvidence) []bomSourcePage {
	pages := []bomSourcePage{}
	for _, seg := range segments {
		if seg.Kind != "PAGE" {
			continue
		}
		pn := bomPageNumber(seg.Locator)
		if pn <= 0 {
			continue
		}
		if len(pages) == 0 || pages[len(pages)-1].Page != pn {
			pages = append(pages, bomSourcePage{Page: pn})
		}
		pg := &pages[len(pages)-1]
		pg.Chunks = append(pg.Chunks, bomSourceChunk{len(pg.Text), seg.Ordinal})
		pg.Text += seg.Content
	}
	return pages
}
func (pg bomSourcePage) ordinalAt(offset int) int {
	result := 0
	for _, ch := range pg.Chunks {
		if ch.Offset > offset {
			break
		}
		result = ch.Ordinal
	}
	return result
}

func detectTechPackBOM(segments []buyerEvidence) ([]buyerBOMHint, buyerBOMCoverage, []string) {
	hints := []buyerBOMHint{}
	coverage := buyerBOMCoverage{Sections: []string{}, Classification: "EVIDENCE_ONLY"}
	issues := []string{}
	sections := map[string]bool{}
	for _, page := range bomPages(segments) {
		upperPage := strings.ToUpper(page.Text)
		if strings.Contains(upperPage, "- BOM [") || (strings.Contains(upperPage, "ITEM/DESCRIPTION") && strings.Contains(upperPage, "CATEGORY/")) {
			peiHints := detectPEIPLMBOMPage(page)
			if len(peiHints) > 0 {
				hints = append(hints, peiHints...)
				coverage.BOMPages++
				coverage.WithoutVerifiedConsumption += len(peiHints)
				for _, h := range peiHints {
					if !sections[h.Section] {
						sections[h.Section] = true
						coverage.Sections = append(coverage.Sections, h.Section)
					}
				}
			}
			continue
		}
		if !strings.Contains(upperPage, "BOM:") {
			continue
		}
		lines := strings.Split(page.Text, "\n")
		byteOffset := 0
		foundHeader := false
		activeSection := ""
		colComp, colMat, colPlace, colQty, colComments, colRef, colDesign := -1, -1, -1, -1, -1, -1, -1
		var pending *buyerBOMHint
		flush := func() {
			if pending == nil {
				return
			}
			pending.Component = bomTrimSpace(pending.Component)
			pending.MaterialLabel = bomTrimSpace(pending.MaterialLabel)
			pending.Placement = bomTrimSpace(pending.Placement)
			pending.ReferenceNo = bomTrimSpace(pending.ReferenceNo)
			pending.Colorways = bomTrimSpace(pending.Colorways)
			if pending.Component != "" && pending.MaterialLabel != "" && pending.RawQuantity != "" {
				pending.SuggestedCode = bomSuggestedCode(pending.MaterialLabel, pending.ReferenceNo)
				pending.QuantityState, pending.Hint = bomReason(pending.RawQuantity)
				if uc, note := extractPrintedBOMUnitCost(pending.MaterialLabel+" "+pending.Hint, "Tech Pack"); uc != "" {
					pending.UnitCost = uc
					pending.UnitCostNote = note
				}
				hints = append(hints, *pending)
				coverage.WithoutVerifiedConsumption++
			}
			pending = nil
		}
		pageHasTable := false
		for _, line := range lines {
			lineStart := byteOffset
			byteOffset += len(line) + 1
			if ss := bomSection(line); ss != "" {
				flush()
				activeSection = ss
				if !sections[ss] {
					sections[ss] = true
					coverage.Sections = append(coverage.Sections, ss)
				}
				foundHeader = false
				continue
			}
			c, m, p, q, z, r, d, header := bomHeaderOffsets(line)
			if header && bomSectionKind(activeSection) != "" {
				flush()
				colComp, colMat, colPlace, colQty, colComments, colRef, colDesign = c, m, p, q, z, r, d
				foundHeader = true
				pageHasTable = true
				continue
			}
			if !foundHeader || activeSection == "" || bomSectionKind(activeSection) == "" {
				continue
			}
			if strings.Contains(line, "\f") || strings.Contains(strings.ToLower(line), "page ") && strings.Contains(line, " of ") {
				flush()
				foundHeader = false
				continue
			}
			if len(strings.TrimSpace(line)) == 0 || len(line) < colMat {
				continue
			}
			component := bomRegion(line, colComp, colMat)
			material := bomRegion(line, colMat, colPlace)
			placement := bomRegion(line, colPlace, colQty)
			quantity := bomRegion(line, colQty, colComments)
			refNo, colorways := "", ""
			if colRef > colComments {
				endRef := len(line)
				if colDesign > colRef {
					endRef = colDesign
				}
				refNo = bomRegion(line, colRef, endRef)
			}
			if colDesign > colComments {
				colorways = bomRegion(line, colDesign, len(line))
			}
			isStart := component != "" && bomQuantityText.MatchString(quantity)
			if isStart {
				flush()
				pending = &buyerBOMHint{
					Component:     component,
					MaterialLabel: material,
					Placement:     placement,
					ReferenceNo:   refNo,
					Colorways:     colorways,
					Category:      bomSectionKind(activeSection),
					Section:       activeSection,
					RawQuantity:   quantity,
					SourceOrdinal: page.ordinalAt(lineStart),
					Page:          page.Page,
				}
				continue
			}
			if pending != nil {
				if component != "" {
					pending.Component += " " + component
				}
				if material != "" {
					pending.MaterialLabel += " " + material
				}
				if placement != "" {
					pending.Placement += " " + placement
				}
				if refNo != "" {
					pending.ReferenceNo += " " + refNo
				}
				if colorways != "" {
					pending.Colorways += " " + colorways
				}
			}
		}
		flush()
		if pageHasTable {
			coverage.BOMPages++
		}
	}
	sort.Strings(coverage.Sections)
	coverage.MaterialRows = len(hints)
	if coverage.BOMPages > 0 && len(hints) == 0 {
		issues = append(issues, "A BOM table was detected but no reliable component rows were recognized; inspect the source manually")
	}
	if len(hints) > 0 {
		issues = append(issues, fmt.Sprintf("%d tech-pack BOM row(s) were recognized as evidence only; printed quantities are not verified material consumption and have no validated UOM", len(hints)))
	}
	return hints, coverage, issues
}

var (
	peiBOMCatRe            = regexp.MustCompile(`(?i)\b(FABRIC|BUTTONS|THREAD|ZIPPERS|LABELS?|FLASHER|JOKER\s+TAG|INTERLINING|POCKETING|TRIMS|PACKING)/`)
	peiApprovalOrCommentRe = regexp.MustCompile(`(?i)(?:\bAPPROVED\b|\bNO\s+MIN\b|\bLT\s+\d|/\s*DZ\b|\$\s*[0-9]|^\s*\d+\s*\))`)
	peiFooterOrHeaderRe    = regexp.MustCompile(`(?i)(?:^Printed:|^Copyright|PEI\s+PLM\s+SPECS|Item/Description|Content/Construction)`)
	peiMultiSpaceRe        = regexp.MustCompile(`\s{2,}`)
)

func peiLeftCol(line string, catCol int) string {
	if len(line) == 0 {
		return ""
	}
	cut := len(line)
	if catCol > 4 && catCol-2 < cut {
		cut = catCol - 2
	}
	raw := strings.TrimRight(line[:cut], " \t")
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	// If multiple wide columns appear inside the slice, take only the left description column
	parts := peiMultiSpaceRe.Split(strings.TrimSpace(raw), 2)
	return strings.TrimSpace(parts[0])
}

func detectPEIPLMBOMPage(page bomSourcePage) []buyerBOMHint {
	out := []buyerBOMHint{}
	lines := strings.Split(page.Text, "\n")
	// Precompute byte offsets for each line so SourceOrdinal stays exact
	offsets := make([]int, len(lines))
	off := 0
	for i, ln := range lines {
		offsets[i] = off
		off += len(ln) + 1
	}

	// Track which line indices are anchor rows so continuation capture stops cleanly
	isAnchor := make([]bool, len(lines))
	type peiMatch struct {
		lineIdx  int
		codeIdx  int
		catCol   int
		catRaw   string
		cat      string
		itemCode string
		qty      string
		extra    string
	}
	matches := []peiMatch{}
	for i, line := range lines {
		loc := peiBOMCatRe.FindStringSubmatchIndex(line)
		if loc == nil || loc[0] < 3 {
			continue
		}
		catRaw := strings.ToUpper(line[loc[2]:loc[3]])
		cat := "TRIM"
		if catRaw == "FABRIC" || catRaw == "POCKETING" || catRaw == "INTERLINING" {
			cat = "FABRIC"
		}
		left := strings.TrimSpace(line[:loc[0]])
		if left == "" {
			continue
		}
		codeIdx := i
		itemCode := left
		qty := ""
		extra := ""

		// Generic multi-line wrapped category handling (e.g. "POCKET" on line i-1, "FLASHER/" on line i):
		// When the "/" category token wrapped onto the comment/approval line, recover the actual item code
		// and quantity from the immediately preceding line (lines[i-1]).
		if i > 0 && !isAnchor[i-1] && peiApprovalOrCommentRe.MatchString(left) {
			prev := strings.TrimSpace(lines[i-1])
			if prev != "" && !peiFooterOrHeaderRe.MatchString(prev) && !peiApprovalOrCommentRe.MatchString(prev) {
				cols := peiMultiSpaceRe.Split(prev, -1)
				if len(cols) >= 1 && strings.TrimSpace(cols[0]) != "" {
					codeIdx = i - 1
					itemCode = strings.TrimSpace(cols[0])
					if len(cols) >= 2 && bomQuantityText.MatchString(strings.TrimSpace(cols[1])) {
						qty = strings.TrimSpace(cols[1])
						if len(cols) >= 3 && len(strings.TrimSpace(cols[2])) <= 24 {
							catRaw = strings.ToUpper(strings.TrimSpace(cols[2])) + " " + catRaw
						}
					}
					extra = left
				}
			}
		}

		if qty == "" {
			fields := strings.Fields(itemCode)
			if len(fields) >= 2 && bomQuantityText.MatchString(fields[len(fields)-1]) {
				qty = fields[len(fields)-1]
				itemCode = strings.TrimSpace(strings.Join(fields[:len(fields)-1], " "))
			}
		}

		isAnchor[i] = true
		isAnchor[codeIdx] = true
		matches = append(matches, peiMatch{
			lineIdx:  i,
			codeIdx:  codeIdx,
			catCol:   loc[0],
			catRaw:   catRaw,
			cat:      cat,
			itemCode: itemCode,
			qty:      qty,
			extra:    extra,
		})
	}

	for idx, m := range matches {
		nextStop := len(lines)
		if idx+1 < len(matches) {
			nextStop = matches[idx+1].codeIdx
		}
		descParts := []string{m.itemCode}
		if m.extra != "" {
			descParts = append(descParts, m.extra)
		}
		// Gather up to 3 clean left-column spec continuation lines (fabric content, GSM, button/zipper finish, nominated mill)
		for k := m.lineIdx + 1; k < nextStop && len(descParts) < 4; k++ {
			ln := lines[k]
			if strings.TrimSpace(ln) == "" || peiFooterOrHeaderRe.MatchString(strings.TrimSpace(ln)) {
				continue
			}
			col := peiLeftCol(ln, m.catCol)
			if col == "" || peiFooterOrHeaderRe.MatchString(col) {
				continue
			}
			// Skip long numbered multi-vendor approval matrices ("1) RPAC...", "2) BEIJING...")
			if regexp.MustCompile(`^\d+\s*\)`).MatchString(col) {
				break
			}
			if !strings.EqualFold(col, m.itemCode) {
				descParts = append(descParts, col)
			}
		}
		fullDesc := strings.Join(descParts, " · ")
		if len(fullDesc) > 190 {
			fullDesc = strings.TrimSpace(fullDesc[:190])
		}
		state, hint := bomReason(m.qty)
		uc, ucNote := extractPrintedBOMUnitCost(fullDesc, "Tech Pack")
		out = append(out, buyerBOMHint{
			Component:     m.itemCode,
			MaterialLabel: fullDesc,
			SuggestedCode: bomSuggestedCode(m.itemCode, ""),
			Category:      m.cat,
			Section:       "PEI PLM " + m.catRaw,
			RawQuantity:   m.qty,
			UnitCost:      uc,
			UnitCostNote:  ucNote,
			QuantityState: state,
			SourceOrdinal: page.ordinalAt(offsets[m.codeIdx]),
			Page:          page.Page,
			Hint:          hint,
		})
	}
	return out
}
