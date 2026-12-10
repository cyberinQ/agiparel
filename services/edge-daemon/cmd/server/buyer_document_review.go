// Author: Sunil Jain, CyberinQ LLC
// Gate 06.5-C1: customer-agnostic mapping of extracted buyer evidence into *proposed* PO/BOM records,
// with pre-save colleague conflict detection and line-by-line discrepancy reconciliation.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/intake"
)

type buyerEvidence struct {
	Ordinal int             `json:"ordinal"`
	Kind    string          `json:"kind"`
	Locator json.RawMessage `json:"locator"`
	Content string          `json:"content"`
}
type buyerSource struct {
	ID        string          `json:"id"`
	Filename  string          `json:"filename"`
	SHA256    string          `json:"sha256"`
	Status    string          `json:"status"`
	Format    string          `json:"format"`
	Segments  []buyerEvidence `json:"segments"`
	Truncated bool            `json:"truncated"`
}
type buyerDrawing struct {
	DocumentID string `json:"document_id,omitempty"`
	Title      string `json:"title"`
	Source     string `json:"source"`
	Page       int    `json:"page"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	DataURL    string `json:"data_url"`
	SHA256     string `json:"sha256"`
}
type buyerSKU struct {
	MaterialNumber string `json:"material_number,omitempty"`
	BuyerStyleNo   string `json:"buyer_style_no,omitempty"`
	Color          string `json:"color"`
	Size           string `json:"size"`
	UPC            string `json:"upc"`
	PackRatio      string `json:"pack_ratio,omitempty"`
	BlisterRatio   int    `json:"blister_ratio,omitempty"`
	Quantity       int64  `json:"quantity"`
	Cases          string `json:"cases,omitempty"`
	UnitCost       string `json:"unit_cost,omitempty"`
	LineTotal      string `json:"line_total,omitempty"`
	SourceOrdinal  int    `json:"source_ordinal"`
}
type buyerMaterial struct {
	ColorCode      string `json:"color_code,omitempty"`
	StyleCode      string `json:"style_code,omitempty"`
	SKU            string `json:"material_sku"`
	Category       string `json:"category"`
	Description    string `json:"description,omitempty"`
	SupplierName   string `json:"supplier_name,omitempty"`
	PerGarment     string `json:"per_garment"`
	UOM            string `json:"uom"`
	AllowanceValue string `json:"allowance_value,omitempty"`
	AllowanceMode  string `json:"allowance_mode,omitempty"`
	UnitCost       string `json:"unit_cost,omitempty"`
	SourceOrdinal  int    `json:"source_ordinal"`
}
type buyerOrderDetails struct {
	SalesOrderNo     string            `json:"sales_order_no,omitempty"`
	CustomerPONo     string            `json:"customer_po_no,omitempty"`
	ProgramNo        string            `json:"program_no,omitempty"`
	SupplierNo       string            `json:"supplier_no,omitempty"`
	PLMNo            string            `json:"plm_no,omitempty"`
	ProjectNo        string            `json:"project_no,omitempty"`
	BuyerStyleNo     string            `json:"buyer_style_no,omitempty"`
	MaterialNo       string            `json:"material_no,omitempty"`
	Customer         string            `json:"customer,omitempty"`
	Buyer            string            `json:"buyer,omitempty"`
	BrandManager     string            `json:"brand_manager,omitempty"`
	CountryOfOrigin  string            `json:"country_of_origin,omitempty"`
	FactoryID        string            `json:"factory_id,omitempty"`
	VendorCode       string            `json:"vendor_code,omitempty"`
	GoodsSupplier    string            `json:"goods_supplier,omitempty"`
	ShipTo           string            `json:"ship_to,omitempty"`
	Warehouse        string            `json:"warehouse,omitempty"`
	Season           string            `json:"season,omitempty"`
	SeasonCode       string            `json:"season_code,omitempty"`
	Dept             string            `json:"dept,omitempty"`
	Fineline         string            `json:"fineline,omitempty"`
	RetailPrice      string            `json:"retail_price,omitempty"`
	UnitCost         string            `json:"unit_cost,omitempty"`
	TotalOrderValue  string            `json:"total_order_value,omitempty"`
	TotalCases       string            `json:"total_cases,omitempty"`
	ItemDesc         string            `json:"item_desc,omitempty"`
	InWhseDate       string            `json:"in_whse_date,omitempty"`
	MABD             string            `json:"mabd,omitempty"`
	RequiredDelivery string            `json:"required_delivery_date,omitempty"`
	CancelDate       string            `json:"cancel_date,omitempty"`
	ValidFromDate    string            `json:"valid_from_date,omitempty"`
	ExFactoryDate    string            `json:"ex_factory_date,omitempty"`
	ExPortDate       string            `json:"ex_port_date,omitempty"`
	ETAToPort        string            `json:"eta_to_port,omitempty"`
	DeliveryDate     string            `json:"delivery_date,omitempty"`
	Incoterms        string            `json:"incoterms,omitempty"`
	PortOfExit       string            `json:"port_of_exit,omitempty"`
	PortOfEntry      string            `json:"port_of_entry,omitempty"`
	FreightForwarder string            `json:"freight_forwarder,omitempty"`
	ShipMode         string            `json:"ship_mode,omitempty"`
	FabricSpec       string            `json:"fabric_spec,omitempty"`
	FabricContent    string            `json:"fabric_content,omitempty"`
	FabricWeightGSM  string            `json:"fabric_weight_gsm,omitempty"`
	FabricCategory   string            `json:"fabric_category,omitempty"`
	HTSCode          string            `json:"hts_code,omitempty"`
	Accessories      map[string]string `json:"accessories,omitempty"`
	PackingRules     []string          `json:"packing_rules,omitempty"`
	PackingMode      string            `json:"packing_mode,omitempty"`
	BlisterMode      string            `json:"blister_mode,omitempty"`
	PcsPerCarton     int               `json:"pcs_per_carton,omitempty"`
	PcsPerBlister    int               `json:"pcs_per_blister,omitempty"`
}

type buyerReconciliationFlag struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Category string `json:"category"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

type buyerPreOBHint struct {
	Section               string `json:"section,omitempty"`
	OperationCode         string `json:"operation_code"`
	OperationName         string `json:"operation_name"`
	MachineClass          string `json:"machine_class"`
	MachineType           string `json:"machine_type,omitempty"`
	Frequency             int    `json:"frequency,omitempty"`
	ReaderID              string `json:"reader_id,omitempty"`
	SkillGrade            string `json:"skill_grade"`
	DefaultSAM            string `json:"default_sam,omitempty"`
	TrackBundleAlone      bool   `json:"track_bundle_alone,omitempty"`
	TrackBundleWithBundle bool   `json:"track_bundle_with_bundle,omitempty"`
	TrackSinglePc         bool   `json:"track_single_pc,omitempty"`
	TrackValidate         bool   `json:"track_validate,omitempty"`
	FeatureSlot           string `json:"feature_slot,omitempty"`
	CTQNote               string `json:"ctq_note,omitempty"`
	SourceNote            string `json:"source_note"`
}
type techPackInquiryProfile struct {
	StyleCode      string   `json:"style_code"`
	Buyer          string   `json:"buyer"`
	Brand          string   `json:"brand,omitempty"`
	Season         string   `json:"season,omitempty"`
	ItemDesc       string   `json:"item_desc,omitempty"`
	FabricRef      string   `json:"fabric_ref,omitempty"`
	FabricContent  string   `json:"fabric_content,omitempty"`
	FabricGSM      string   `json:"fabric_gsm,omitempty"`
	Colors         []string `json:"colors"`
	Sizes          []string `json:"sizes"`
	EstimatedQty   int64    `json:"estimated_qty,omitempty"`
	TargetShipDate string   `json:"target_ship_date,omitempty"`
}

func extractTechPackInquiryProfile(bom buyerSource, techHints []buyerBOMHint, existingOpts []buyerOrderOption) techPackInquiryProfile {
	prof := techPackInquiryProfile{}
	fullText := joinSegmentText(bom.Segments)
	firstPagesText := ""
	for i, seg := range bom.Segments {
		if i >= 4 {
			break
		}
		firstPagesText += "\n" + seg.Content
	}

	// 1. Style Code (must contain at least one digit so garment words like DRESS/SLIM/PANT never match)
	hasDigit := regexp.MustCompile(`\d`)
	if len(existingOpts) > 0 && strings.TrimSpace(existingOpts[0].StyleCode) != "" && hasDigit.MatchString(existingOpts[0].StyleCode) {
		prof.StyleCode = strings.ToUpper(strings.TrimSpace(existingOpts[0].StyleCode))
	}
	if prof.StyleCode == "" {
		cand := strings.ToUpper(strings.TrimSpace(extractFirstMatch(firstPagesText+"\n"+fullText,
			`(?im)\bStyle\s*(?:No\.?|#|Code)\s*[:#]\s*([A-Z0-9][A-Z0-9_./-]{2,24})`,
			`(?im)\bArticle\s*(?:No\.?|#)\s*[:#]\s*([A-Z0-9][A-Z0-9_./-]{2,24})`,
			`(?im)\bProduct\s*(?:No\.?|#|Code)\s*[:#]\s*([A-Z0-9][A-Z0-9_./-]{2,24})`,
		)))
		if hasDigit.MatchString(cand) {
			prof.StyleCode = cand
		}
	}
	if prof.StyleCode == "" {
		base := strings.TrimSuffix(bom.Filename, filepath.Ext(bom.Filename))
		if m := regexp.MustCompile(`(?i)\b([A-Z]{2,5}[-\s]?\d{3,6}[A-Z0-9]{0,5}|WM-[A-Z0-9]{5,12}|\d{5,8})\b`).FindStringSubmatch(base); len(m) > 1 {
			prof.StyleCode = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(m[1]), " ", ""))
		}
	}
	if prof.StyleCode == "" {
		cleaned := regexp.MustCompile(`(?im)Fab\.?\s*Ref\.?\s*#?\s*:\s*\S+`).ReplaceAllString(firstPagesText, "")
		if m := regexp.MustCompile(`\b([A-Z]{2,5}\d{3,6}[A-Z0-9]{0,4})\b`).FindStringSubmatch(cleaned); len(m) > 1 {
			prof.StyleCode = strings.ToUpper(strings.TrimSpace(m[1]))
		}
	}
	if prof.StyleCode == "" {
		prof.StyleCode = "STYLE-01"
	}

	// 2. Brand & Buyer / Customer (reject care-label instructions, GSpecs/Type noise, and multi-column PDF bleed)
	badBrandRe := regexp.MustCompile(`(?i)\b(DEVELOPED|LOCALLY|GSPEC|TYPE|PAGE|STYLE|TECH|PACK|SUMMARY|BOM|SPEC|DATE|SEE\s+BOM|CARE|WASH|NONE|N/A)\b`)
	multiSpaceSplitRe := regexp.MustCompile(`\s{2,}|\t+`)
	cleanColumnField := func(raw string) string {
		s := strings.TrimSpace(raw)
		if s == "" {
			return ""
		}
		parts := multiSpaceSplitRe.Split(s, 2)
		return strings.TrimSpace(parts[0])
	}
	if prof.StyleCode != "" {
		// e.g., "SAVANE SWBS9064 SPRING 2019" -> brand immediately before style code
		re := regexp.MustCompile(`(?im)\b([A-Z][A-Z0-9&' -]{2,28}?)\s+` + regexp.QuoteMeta(prof.StyleCode) + `\b`)
		if m := re.FindStringSubmatch(firstPagesText); len(m) > 1 {
			cand := cleanColumnField(m[1])
			if !badBrandRe.MatchString(cand) {
				prof.Brand = cand
			}
		}
	}
	if prof.Brand == "" {
		cand := cleanColumnField(extractFirstMatch(firstPagesText, `(?im)\bBrand\s*[:\-]\s*([A-Za-z0-9 &.,'/-]{2,48})`))
		if cand != "" && !badBrandRe.MatchString(cand) {
			prof.Brand = cand
		}
	}
	prof.Buyer = cleanColumnField(extractFirstMatch(firstPagesText+"\n"+fullText,
		`(?im)\bSUB\s*-\s*([A-Z][A-Z0-9 &.,'/-]{3,60}?)(?:\s+Fab\.|\s+Description|\s+SPRING|\s+FALL|\s+SUMMER|\s+WINTER|\n|$)`,
		`(?im)\b(?:Customer|Buyer|Account|Client)\s*[:\-]\s*([A-Za-z0-9 &.,'/-]{2,72})`,
		`(?im)\b([A-Z][A-Z0-9 &'.,-]{3,52}\s+(?:INTERNATIONAL|APPAREL|STORES|RETAIL|BRANDS|LLC|INC|LTD|CORP)\b[^|\n]{0,20})`,
	))
	if badBrandRe.MatchString(prof.Buyer) {
		prof.Buyer = ""
	}
	if idx := strings.Index(strings.ToUpper(prof.Buyer), "FAB."); idx > 3 {
		prof.Buyer = strings.TrimSpace(prof.Buyer[:idx])
	}
	if prof.Buyer == "" && prof.Brand != "" {
		prof.Buyer = prof.Brand
	} else if prof.Buyer != "" && prof.Brand != "" && !strings.Contains(strings.ToUpper(prof.Buyer), strings.ToUpper(prof.Brand)) {
		prof.Buyer = prof.Buyer + " · " + prof.Brand
	}

	// 3. Item Description, Season, Fabric Ref / Content / GSM
	prof.ItemDesc = cleanColumnField(extractFirstMatch(firstPagesText+"\n"+fullText,
		`(?im)\bDescription\s*:\s*([^\n]{3,110})`,
		`(?im)\bStyle\s+Desc(?:ription)?\s*:\s*([^\n]{3,110})`,
		`(?im)\bGarment\s+Type\s*:\s*([^\n]{3,80})`,
	))
	if idx := strings.Index(prof.ItemDesc, "Pttn."); idx > 3 {
		prof.ItemDesc = strings.TrimSpace(prof.ItemDesc[:idx])
	}
	prof.Season = cleanColumnField(extractFirstMatch(firstPagesText,
		`(?im)\bSeason\s*[:\-]\s*([A-Za-z0-9 /_-]{2,32})`,
		`(?im)\b((?:SPRING|SUMMER|FALL|AUTUMN|WINTER|HOLIDAY|RESORT)\s+20\d{2})\b`,
		`(?im)\b((?:SP|SS|FA|FW|SU|WI|HO)20\d{2})\b`,
	))
	prof.FabricRef = strings.TrimSpace(extractFirstMatch(firstPagesText+"\n"+fullText,
		`(?im)Fab\.?\s*Ref\.?\s*#?\s*:\s*([A-Za-z0-9_./-]{3,40})`,
		`(?im)\bFabric\s+(?:Ref|Code|No\.?|#)\s*:\s*([A-Za-z0-9_./-]{3,40})`,
	))
	prof.FabricGSM = strings.TrimSpace(extractFirstMatch(fullText,
		`(?im)\b(\d{2,3}(?:\.\d+)?\s*(?:GSM|G/M2|OZ/YD2|OZ))\b`,
	))
	prof.FabricContent = strings.TrimSpace(extractFirstMatch(fullText,
		`(?im)(\d{1,3}%\s*[A-Z][A-Za-z]+(?:\s*[/,+ ]\s*\d{1,3}%\s*[A-Z][A-Za-z]+){0,3})`,
	))

	// 4. Real Colorways from Tech Pack BOM hints + Colorway headers
	// Strictly filter out hangtag marketing copy ("FOUR-WAY STRETCH", "WRINKLE RESISTANT", "EXPANDABLE WAIST"),
	// repeated-word PDF OCR artifacts, and BOM component descriptions.
	colorSeen := map[string]bool{}
	noiseColor := regexp.MustCompile(`(?i)^(ALL|ALL COLORS|SELF|DTM|D\.T\.M\.?|MATCH|MATCHING|N/A|NA|TBD|NONE|ASSORTED|STANDARD|WHITE/BLACK|SEE BOM|VARIOUS|MULTI|SOLID|PRINT|MAIN|BODY|LINING|TRIM|POCKET|CONTRAST|COLOR|COLORWAY|COLORWAYS)$`)
	nonColorCopyRe := regexp.MustCompile(`(?i)\b(STRETCH|WAIST|EXPAND|WRINKLE|RESIST|CARE|IRON|EASY|WASH|DRY|TYPE|LABEL|TAG|HANGTAG|POCKET|BUTTON|ZIPPER|THREAD|INTERLINING|LINING|WAISTBAND|FUSIBLE|TWILL|POLYESTER|POLY|COTTON|SPANDEX|ELASTANE|NYLON|FABRIC|TRIM|GARMENT|PROGRAM|BULLETIN|FOLD|PACK|HANGER|SIZER|LOGO|ARTWORK|CONSTRUCTION|SPECIAL|NOTE|MEMO|FIT|SLIM|FLAT|FRONT|PANT|TROUSER|MENS|WOMENS|PERFORMANCE|COMFORT|FLEX|FOUR-WAY|4-WAY|2-WAY|GSM|INCH|CM|MM|YD|YDS|PCS|PKG|PAGE|SPEC|SIZE)\b`)
	realColorWordRe := regexp.MustCompile(`(?i)\b(BLACK|WHITE|NAVY|BLUE|KHAKI|CHARCOAL|GREY|GRAY|STONE|OLIVE|TAN|BROWN|BEIGE|SAND|GREEN|RED|BURGUNDY|WINE|SLATE|GRAPHITE|PUTTY|TIMBER|ESPRESSO|INDIGO|DENIM|IVORY|CREAM|SILVER|GOLD|PEWTER|TAUPE|CHOCOLATE|CAMEL|RUST|CORAL|PINK|PURPLE|PLUM|TEAL|MINT|SAGE|FOREST|MAROON|OCHRE|MUSTARD|ORANGE|YELLOW|COAL|ASH|BONE|NATURAL|ECRU|COBALT|SKY|MIDNIGHT|ONYX|JET|CINDER|SMOKE|FLINT|DRIFTWOOD|WALNUT|CHESTNUT|MOCHA|BARK|MOSS|ARMY|CAMO|HEATHER|MIDNIGHT|STEEL|IRON|CLAY|PEBBLE|SABLE|FOG|CHALK|OAT|WHEAT|TOBACCO|COGNAC|MAHOGANY|MERLOT|GARNET|BERRY|ROSE|BLUSH|LAVENDER|LILAC|AQUA|TURQUOISE|EMERALD|HUNTER|LIME|CITRUS|COPPER|BRONZE|PEARL|SNOW|CARBON|OBSIDIAN|ANTHRACITE|SHADOW|STORM|OCEAN|MARINE|ROYAL|ICE|FROST|CREME|ALMOND|BISCUIT|FAWN|DUNE|DESERT|CANYON|TERRA|SIENNA|UMBER|CEDAR|CYPRESS|PINE|SPRUCE|FERN|LICHEN|THYME|BASIL|CELERY|CLOVER|KELLY|JADE)\b`)
	hasRepeatedWord := func(s string) bool {
		toks := strings.Fields(strings.ToUpper(s))
		for i := 1; i < len(toks); i++ {
			if toks[i] == toks[i-1] {
				return true
			}
		}
		return false
	}
	addColor := func(raw string) {
		c := strings.TrimSpace(regexp.MustCompile(`\s+`).ReplaceAllString(raw, " "))
		c = strings.Trim(c, " -:,;|()[]{}")
		// Strip trailing single-letter truncation artifacts (e.g. "BLACK W/" split on "/" -> "BLACK W")
		c = strings.TrimSpace(regexp.MustCompile(`(?i)\s+[A-Z]$`).ReplaceAllString(c, ""))
		if len(c) < 3 || len(c) > 30 || noiseColor.MatchString(c) {
			return
		}
		if strings.ContainsAny(c, "()[]{}") || hasRepeatedWord(c) || len(strings.Fields(c)) > 4 {
			return
		}
		// Reject pure numbers, measurement strings, or garment/hangtag feature copy
		if regexp.MustCompile(`^[\d./\s"'-]+$`).MatchString(c) || nonColorCopyRe.MatchString(c) {
			return
		}
		// Require at least one recognized color word (prevents random PDF table words becoming colorways)
		if !realColorWordRe.MatchString(c) {
			return
		}
		key := strings.ToUpper(c)
		if !colorSeen[key] && len(prof.Colors) < 12 {
			colorSeen[key] = true
			prof.Colors = append(prof.Colors, key)
		}
	}
	for _, h := range techHints {
		if strings.TrimSpace(h.Colorways) == "" {
			continue
		}
		for _, part := range regexp.MustCompile(`[,;/|]+`).Split(h.Colorways, -1) {
			addColor(part)
		}
	}
	// Also scan Summary/BOM pages for standard PLM colorway codes like "001 BLACK", "410 NAVY", "250 BRITISH KHAKI"
	colorCodeRe := regexp.MustCompile(`\b(\d{3,4}\s+(?:BLACK|NAVY|KHAKI|CHARCOAL|GREY|GRAY|STONE|OLIVE|TAN|BROWN|BLUE|WHITE|IVORY|BEIGE|SAND|GREEN|RED|BURGUNDY|WINE|SLATE|GRAPHITE|PUTTY|TIMBER|ESPRESSO|INDIGO|DENIM|DARK\s+[A-Z]+|LIGHT\s+[A-Z]+|MED\s+[A-Z]+|BRITISH\s+KHAKI|TRUE\s+NAVY|JET\s+BLACK))\b`)
	for _, m := range colorCodeRe.FindAllStringSubmatch(strings.ToUpper(firstPagesText+"\n"+fullText), 30) {
		if len(m) > 1 {
			addColor(m[1])
		}
	}
	if len(prof.Colors) == 0 {
		if line := extractFirstMatch(firstPagesText+"\n"+fullText, `(?im)\bColorways?\s*[:\-]\s*([^\n]{3,120})`, `(?im)\bColors?\s*[:\-]\s*([^\n]{3,120})`); line != "" {
			for _, part := range regexp.MustCompile(`[,;/|]+`).Split(line, -1) {
				addColor(part)
			}
		}
	}

	// 5. Real Graded Sizes from active Graded Spec pages (explicitly ignoring *_DNU superseded pages!)
	sizeSeen := map[string]bool{}
	for _, seg := range bom.Segments {
		up := strings.ToUpper(seg.Content)
		if strings.Contains(up, "_DNU") || strings.Contains(up, "DO NOT USE") {
			continue
		}
		// Match explicit Size Range header
		if sr := extractFirstMatch(seg.Content, `(?im)\bSize\s+Range\s*[:\-]\s*([^\n]{2,60})`); sr != "" {
			for _, tok := range regexp.MustCompile(`[\s,/-]+`).Split(strings.ToUpper(sr), -1) {
				if genericSizeTokenRe.MatchString(tok) && !sizeSeen[tok] && len(prof.Sizes) < 12 {
					sizeSeen[tok] = true
					prof.Sizes = append(prof.Sizes, tok)
				}
			}
		}
		// Match graded spec header runs like "28 30 32 34 36 38 40 42" or "XS S M L XL XXL"
		if len(prof.Sizes) == 0 && (strings.Contains(up, "GSPEC") || strings.Contains(up, "SPEC") || strings.Contains(up, "POM") || strings.Contains(up, "TOL")) {
			if m := regexp.MustCompile(`\b(28\s+30\s+32\s+34(?:\s+36)?(?:\s+38)?(?:\s+40)?(?:\s+42)?(?:\s+44)?)\b`).FindStringSubmatch(up); len(m) > 1 {
				for _, tok := range strings.Fields(m[1]) {
					if !sizeSeen[tok] {
						sizeSeen[tok] = true
						prof.Sizes = append(prof.Sizes, tok)
					}
				}
			} else if m := regexp.MustCompile(`\b((?:XXS\s+)?(?:XS\s+)?S\s+M\s+L\s+XL(?:\s+(?:XXL|2XL))?(?:\s+(?:XXXL|3XL))?)\b`).FindStringSubmatch(up); len(m) > 1 {
				for _, tok := range strings.Fields(m[1]) {
					if !sizeSeen[tok] {
						sizeSeen[tok] = true
						prof.Sizes = append(prof.Sizes, tok)
					}
				}
			}
		}
	}

	// 6. Optional Estimated Qty & Target Ex-Factory / Delivery Date if present in Tech Pack
	if qStr := extractFirstMatch(firstPagesText,
		`(?im)\b(?:Est(?:imated)?\.?\s*Qty|Order\s+Qty|Projection|Forecast\s+Qty|Quantity)\s*[:\-]\s*([0-9,]{2,12})`,
	); qStr != "" {
		if qv, err := strconv.ParseInt(strings.ReplaceAll(qStr, ",", ""), 10, 64); err == nil && qv >= 10 && qv <= 5000000 {
			prof.EstimatedQty = qv
		}
	}
	if dStr := extractFirstMatch(firstPagesText,
		`(?im)\b(?:Ex[- ]?Factory|Delivery\s+Date|Ship\s+Date|In[- ]?DC|Target\s+Date)\s*[:\-]\s*(\d{4}-\d{2}-\d{2}|\d{1,2}/\d{1,2}/\d{2,4})`,
	); dStr != "" {
		if t, err := time.Parse("2006-01-02", dStr); err == nil {
			prof.TargetShipDate = t.Format("2006-01-02")
		} else if t, err := time.Parse("01/02/2006", dStr); err == nil {
			prof.TargetShipDate = t.Format("2006-01-02")
		} else if t, err := time.Parse("1/2/2006", dStr); err == nil {
			prof.TargetShipDate = t.Format("2006-01-02")
		}
	}

	return prof
}

type buyerOrderOption struct {
	PONumber    string             `json:"po_number"`
	StyleCode   string             `json:"style_code"`
	SKUs        []buyerSKU         `json:"skus"`
	Details     *buyerOrderDetails `json:"details,omitempty"`
	POMaterials []buyerBOMHint     `json:"po_materials,omitempty"`
}
type buyerReviewRequest struct {
	PODocumentID    string             `json:"po_document_id"`
	BOMDocumentID   string             `json:"bom_document_id"`
	PONumber        string             `json:"po_number"`
	StyleCode       string             `json:"style_code"`
	SKUs            []buyerSKU         `json:"skus"`
	Materials       []buyerMaterial    `json:"materials"`
	OrderDetails    *buyerOrderDetails `json:"order_details,omitempty"`
	ReviewNote      string             `json:"review_note"`
	Acknowledged    bool               `json:"acknowledged"`
	SupersedeDigest string             `json:"supersede_digest,omitempty"`
}
type buyerFieldDiff struct {
	Scope          string `json:"scope"`
	Key            string `json:"key"`
	ColleagueValue string `json:"colleague_value"`
	YourValue      string `json:"your_value"`
}
type buyerSavedDraft struct {
	HandoffID    string          `json:"handoff_id"`
	IntakeID     string          `json:"intake_id"`
	PONumber     string          `json:"po_number"`
	StyleCode    string          `json:"style_code"`
	OrderedQty   int64           `json:"ordered_qty"`
	SourceDigest string          `json:"source_digest"`
	ReviewedBy   string          `json:"reviewed_by"`
	ReviewNote   string          `json:"review_note"`
	CapturedAt   time.Time       `json:"captured_at"`
	SKUs         []buyerSKU      `json:"skus"`
	Materials    []buyerMaterial `json:"materials"`
}

var (
	buyerCell            = regexp.MustCompile(`^([A-Z]{1,3})[0-9]+:\s*(.*)$`)
	buyerHeaderNoise     = regexp.MustCompile(`[^a-z0-9]+`)
	genericCompositePORe = regexp.MustCompile(`(?im)^\s*([A-Za-z0-9_-]{2,24})\s+(?:SO/PO#|PO\s*#|ORDER\s*#)\s*[:/]?\s*([A-Za-z0-9_-]{3,32})?`)
	genericStyleRe       = regexp.MustCompile(`(?im)(?:PROJECT\s*#|STYLE\s*(?:CODE|#|NO\.?)|ARTICLE\s*#|ITEM\s*#)\s*:\s*([A-Za-z0-9_./-]{2,64})`)
	genericSizeTokenRe   = regexp.MustCompile(`^(?:[2-5][0-9]|[0-9]{1,2}(?:W|L|X[0-9]{2})?|XXS|XS|S|M|L|XL|[2-6]XL|OS)$`)
	genericStyleTokenRe  = regexp.MustCompile(`^[A-Z]{2,6}[0-9]{3,16}[A-Z0-9_-]*$`)
)

func buyerHeader(s string) string {
	return strings.Trim(buyerHeaderNoise.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "_"), "_")
}
func buyerField(m map[string]string, keys ...string) string {
	for _, key := range keys {
		if x, ok := m[key]; ok && strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}
func buyerSegmentValues(x buyerEvidence) (map[string]string, bool) {
	m := map[string]string{}
	switch x.Kind {
	case "ROW":
		var vals []string
		if json.Unmarshal([]byte(x.Content), &vals) != nil {
			return nil, false
		}
		for i, v := range vals {
			m[strconv.Itoa(i)] = strings.TrimSpace(v)
		}
	case "SHEET_ROW":
		for _, chunk := range strings.Split(x.Content, " | ") {
			hit := buyerCell.FindStringSubmatch(strings.TrimSpace(chunk))
			if len(hit) == 3 {
				m[hit[1]] = strings.TrimSpace(hit[2])
			}
		}
	default:
		return nil, false
	}
	return m, len(m) > 0
}
func buyerScope(x buyerEvidence) string {
	var l struct {
		Sheet string `json:"sheet"`
		Page  int    `json:"page"`
	}
	_ = json.Unmarshal(x.Locator, &l)
	if l.Sheet != "" {
		return l.Sheet
	}
	return strconv.Itoa(l.Page)
}
func buyerHeadersFromRow(m map[string]string) (map[string]string, bool) {
	mapping := map[string]string{}
	hits := 0
	for col, value := range m {
		norm := buyerHeader(value)
		if norm == "" {
			continue
		}
		mapping[col] = norm
		switch norm {
		case "po_number", "purchase_order", "po_no", "style_code", "style", "ordered_qty", "order_qty", "quantity", "qty", "color_code", "color", "size_code", "size", "material_sku", "item_code", "qty_per_garment", "consumption", "uom", "unit":
			hits++
		}
	}
	return mapping, hits >= 2
}
func buyerMappedValues(row map[string]string, header map[string]string) map[string]string {
	out := map[string]string{}
	for col, value := range row {
		if key := header[col]; key != "" {
			out[key] = strings.TrimSpace(value)
		}
	}
	return out
}

func detectBuyerOptions(segments []buyerEvidence) ([]buyerOrderOption, []buyerMaterial, []string) {
	headerByScope := map[string]map[string]string{}
	poMap := map[string]*buyerOrderOption{}
	order := []string{}
	materials := []buyerMaterial{}
	issues := []string{}
	for _, seg := range segments {
		cells, ok := buyerSegmentValues(seg)
		if !ok {
			continue
		}
		scope := buyerScope(seg)
		if h, isHeader := buyerHeadersFromRow(cells); isHeader {
			headerByScope[scope] = h
			continue
		}
		h := headerByScope[scope]
		if len(h) == 0 {
			continue
		}
		row := buyerMappedValues(cells, h)
		po := buyerField(row, "po_number", "purchase_order", "po_no", "po")
		style := buyerField(row, "style_code", "style", "style_no")
		color := buyerField(row, "color_code", "color", "colorway")
		size := buyerField(row, "size_code", "size")
		qtyText := buyerField(row, "ordered_qty", "order_qty", "quantity", "qty")
		if (color != "" || size != "" || po != "" && qtyText != "") &&
			(po == "" || style == "" || color == "" || size == "" || qtyText == "") {
			issues = append(issues, fmt.Sprintf("PO source segment %d has missing order/style/color/size/quantity; inspect the original", seg.Ordinal))
		}
		if po != "" && style != "" && color != "" && size != "" && qtyText != "" {
			qty, err := strconv.ParseInt(strings.ReplaceAll(qtyText, ",", ""), 10, 64)
			if err != nil || qty <= 0 || qty > 100000000 {
				issues = append(issues, fmt.Sprintf("PO source segment %d has invalid quantity", seg.Ordinal))
				continue
			}
			key := po + "\x00" + style
			option := poMap[key]
			if option == nil {
				option = &buyerOrderOption{PONumber: po, StyleCode: style, SKUs: []buyerSKU{}}
				poMap[key] = option
				order = append(order, key)
			}
			option.SKUs = append(option.SKUs, buyerSKU{
				Color:         color,
				Size:          size,
				UPC:           buyerField(row, "upc", "barcode", "ean"),
				Quantity:      qty,
				UnitCost:      buyerField(row, "unit_cost", "unit_price", "price"),
				SourceOrdinal: seg.Ordinal,
			})
		}
		material := buyerField(row, "material_sku", "material_code", "item_code", "material")
		cat := strings.ToUpper(buyerField(row, "category", "material_category", "type"))
		rate := buyerField(row, "qty_per_garment", "consumption", "per_garment")
		uom := buyerField(row, "uom", "unit", "units")
		if material != "" && ((cat != "FABRIC" && cat != "TRIM") || rate == "" || uom == "") {
			issues = append(issues, fmt.Sprintf("BOM source segment %d has missing/invalid category, usage or unit; inspect the original", seg.Ordinal))
		}
		if material != "" && (cat == "FABRIC" || cat == "TRIM") && rate != "" && uom != "" {
			materials = append(materials, buyerMaterial{StyleCode: style, SKU: material, Category: cat, PerGarment: rate, UOM: uom, SourceOrdinal: seg.Ordinal})
		}
	}
	var lastPDFOption *buyerOrderOption
	for _, seg := range segments {
		if mergeCompanionOrderPage(seg, poMap, lastPDFOption) {
			continue
		}
		option, warn := detectStructuredPDFOrder(seg)
		if warn != "" {
			issues = append(issues, warn)
		}
		if option == nil {
			continue
		}
		lastPDFOption = option
		key := option.PONumber + "\x00" + option.StyleCode
		if existing, ok := poMap[key]; ok {
			existing.SKUs = append(existing.SKUs, option.SKUs...)
			if existing.Details == nil {
				existing.Details = option.Details
			}
			if len(existing.POMaterials) == 0 {
				existing.POMaterials = option.POMaterials
			}
		} else {
			poMap[key] = option
			order = append(order, key)
		}
	}
	if len(order) == 0 {
		if opt, warn := detectPrepackSummaryPDFOrder(segments); opt != nil {
			key := opt.PONumber + "\x00" + opt.StyleCode
			poMap[key] = opt
			order = append(order, key)
			if warn != "" {
				issues = append(issues, warn)
			}
		}
	}
	opts := make([]buyerOrderOption, 0, len(order))
	for _, key := range order {
		opts = append(opts, *poMap[key])
	}
	sort.SliceStable(opts, func(i, j int) bool { return opts[i].PONumber+opts[i].StyleCode < opts[j].PONumber+opts[j].StyleCode })
	return opts, materials, issues
}

func detectWalmartSalesOrder(seg buyerEvidence) (*buyerOrderOption, string) {
	return detectStructuredPDFOrder(seg)
}

func extractFirstMatch(text string, patterns ...string) string {
	for _, p := range patterns {
		m := regexp.MustCompile(p).FindStringSubmatch(text)
		if len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

func detectStructuredPDFOrder(seg buyerEvidence) (*buyerOrderOption, string) {
	if seg.Kind != "PAGE" {
		return nil, ""
	}
	upper := strings.ToUpper(seg.Content)
	if !strings.Contains(upper, "ORDER") && !strings.Contains(upper, "PO#") && !strings.Contains(upper, "PO #") {
		return nil, ""
	}
	if !strings.Contains(upper, "UNITS") && !strings.Contains(upper, "TOTAL") && !strings.Contains(upper, "QTY") {
		return nil, ""
	}
	custPO, salesOrderNo := "", ""
	if m := genericCompositePORe.FindStringSubmatch(seg.Content); len(m) >= 2 {
		custPO = strings.TrimSpace(m[1])
		if len(m) >= 3 {
			salesOrderNo = strings.TrimSpace(m[2])
		}
	}
	if custPO == "" {
		custPO = extractFirstMatch(seg.Content, `(?im)(?:CUSTOMER\s+PO\s*#|PURCHASE\s+ORDER\s*#?|PO\s*#|SO/PO\s*#)\s*[:/]?\s*([A-Za-z0-9_-]{2,32})`)
	}
	styleCode := ""
	if m := genericStyleRe.FindStringSubmatch(seg.Content); len(m) == 2 {
		styleCode = strings.TrimSpace(m[1])
	}
	if custPO == "" || styleCode == "" {
		if strings.Contains(upper, "SALES ORDER ITEM INFO") {
			return nil, fmt.Sprintf("Order page in segment %d: PO or style not found; review manually", seg.Ordinal)
		}
		return nil, ""
	}
	sizes, packRatios := []string{}, []string{}
	lines := strings.Split(seg.Content, "\n")
	for _, line := range lines {
		uLine := strings.ToUpper(line)
		if strings.Contains(uLine, "COLOR & UNIT INFORMATION") || strings.Contains(uLine, "PACK RATIO") {
			for _, f := range strings.Fields(line) {
				if f == "PPK" || f == "YES" || f == "NO" {
					break
				}
				if strings.Contains(f, "/") && len(f) <= 8 {
					packRatios = append(packRatios, f)
				}
			}
		}
		if !strings.Contains(uLine, "UNITS") && !strings.Contains(uLine, "QTY") {
			continue
		}
		candidate := line
		if idx := strings.Index(uLine, "ITEM INFO"); idx >= 0 {
			candidate = line[idx+len("ITEM INFO"):]
		} else if idx := strings.Index(uLine, "SIZE"); idx >= 0 {
			candidate = line[idx+len("SIZE"):]
		}
		for _, f := range strings.Fields(candidate) {
			uf := strings.ToUpper(f)
			if uf == "UNITS" || uf == "QTY" || uf == "TOTAL" || uf == "PPK" || uf == "CASES" {
				break
			}
			if genericSizeTokenRe.MatchString(uf) {
				sizes = append(sizes, f)
				continue
			}
			if len(sizes) > 0 {
				break
			}
		}
		if len(sizes) > 0 {
			break
		}
	}
	if len(sizes) < 1 || len(sizes) > 30 {
		if strings.Contains(upper, "SALES ORDER ITEM INFO") {
			return nil, fmt.Sprintf("Order page %d: size columns could not be determined", seg.Ordinal)
		}
		return nil, ""
	}
	poNumber := custPO
	if salesOrderNo != "" {
		poNumber = salesOrderNo
	}
	details := extractGenericPageDetails(seg.Content, custPO, salesOrderNo, styleCode)
	poMats := extractGenericPOMaterials(seg.Ordinal, details)
	option := &buyerOrderOption{PONumber: poNumber, StyleCode: styleCode, SKUs: []buyerSKU{}, Details: details, POMaterials: poMats}
	for _, line := range lines {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(line)), "TOTAL") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < len(sizes)+2 {
			continue
		}
		qtyStart := -1
		for start := 1; start+len(sizes) < len(fields); start++ {
			var sum int64
			allValid := true
			for i := 0; i < len(sizes); i++ {
				v, err := strconv.ParseInt(strings.ReplaceAll(fields[start+i], ",", ""), 10, 64)
				if err != nil || v < 0 || v > 100000000 {
					allValid = false
					break
				}
				sum += v
			}
			if !allValid || sum <= 0 {
				continue
			}
			tot, err := strconv.ParseInt(strings.ReplaceAll(fields[start+len(sizes)], ",", ""), 10, 64)
			if err != nil {
				if start >= 2 && genericStyleTokenRe.MatchString(fields[start-1]) {
					return nil, fmt.Sprintf("Order page %d: size quantities do not equal printed total", seg.Ordinal)
				}
				continue
			}
			if tot != sum {
				return nil, fmt.Sprintf("Order page %d: size quantities do not equal printed total", seg.Ordinal)
			}
			qtyStart = start
			break
		}
		if qtyStart < 1 {
			continue
		}
		prefix := fields[:qtyStart]
		materialNo, buyerStyleNo, color := "", "", ""
		switch {
		case len(prefix) >= 3 && genericStyleTokenRe.MatchString(prefix[len(prefix)-1]):
			materialNo = prefix[0]
			buyerStyleNo = prefix[len(prefix)-1]
			color = strings.Join(prefix[1:len(prefix)-1], "_")
		case len(prefix) == 2 && genericStyleTokenRe.MatchString(prefix[1]):
			color = prefix[0]
			buyerStyleNo = prefix[1]
		default:
			color = strings.Join(prefix, "_")
		}
		if materialNo != "" {
			details.MaterialNo = materialNo
		}
		if buyerStyleNo != "" {
			details.BuyerStyleNo = buyerStyleNo
		}
		totalIdx := qtyStart + len(sizes)
		cases, unitCost, lineTotal := "", "", ""
		for _, tail := range fields[totalIdx+1:] {
			if strings.HasPrefix(tail, "$") || strings.HasPrefix(tail, "€") || strings.HasPrefix(tail, "£") {
				if unitCost == "" {
					unitCost = tail
					details.UnitCost = tail
				} else if lineTotal == "" {
					lineTotal = tail
					details.TotalOrderValue = tail
				}
			} else if cases == "" {
				cases = tail
				details.TotalCases = tail
			}
		}
		for i, size := range sizes {
			q, _ := strconv.ParseInt(strings.ReplaceAll(fields[qtyStart+i], ",", ""), 10, 64)
			if q > 0 {
				ratio := ""
				if i < len(packRatios) {
					ratio = packRatios[i]
				}
				option.SKUs = append(option.SKUs, buyerSKU{
					MaterialNumber: materialNo,
					BuyerStyleNo:   buyerStyleNo,
					Color:          color,
					Size:           size,
					PackRatio:      ratio,
					Quantity:       q,
					Cases:          cases,
					UnitCost:       unitCost,
					LineTotal:      lineTotal,
					SourceOrdinal:  seg.Ordinal,
				})
			}
		}
	}
	if len(option.SKUs) == 0 {
		if strings.Contains(upper, "SALES ORDER ITEM INFO") {
			return nil, fmt.Sprintf("Order page %d: no reconciled color/size detail located", seg.Ordinal)
		}
		return nil, ""
	}
	soLabel := ""
	if salesOrderNo != "" {
		soLabel = " (SO/PO# " + salesOrderNo + ")"
	}
	return option, fmt.Sprintf("Structured order page %d suggested PO %s%s; check project/style mapping, packing and buyer revisions before staging", seg.Ordinal, option.PONumber, soLabel)
}

func mergeCompanionOrderPage(seg buyerEvidence, poMap map[string]*buyerOrderOption, fallback *buyerOrderOption) bool {
	if seg.Kind != "PAGE" || (!strings.Contains(seg.Content, "PRODUCTION ORDER FORM") && !strings.Contains(seg.Content, "PO Terms (Incoterms)")) {
		return false
	}
	custPO := extractFirstMatch(seg.Content, `(?im)\*?Customer\s+PO\s*#:\s*([A-Za-z0-9_-]+)`)
	refStyle := extractFirstMatch(seg.Content, `(?im)(?:Reference|Project|Style)\s*#:\s*([A-Za-z0-9_./-]+)`)
	var target *buyerOrderOption
	for _, opt := range poMap {
		if custPO != "" && (opt.PONumber == custPO || (opt.Details != nil && opt.Details.CustomerPONo == custPO)) {
			if refStyle == "" || opt.StyleCode == refStyle {
				target = opt
				break
			}
		}
	}
	if target == nil {
		target = fallback
	}
	if target == nil {
		return false
	}
	if target.Details == nil {
		target.Details = &buyerOrderDetails{}
	}
	d := target.Details
	if v := extractFirstMatch(seg.Content, `(?im)\*?Required\s+Delivery\s+Date:\s*([0-9/-]+)`); v != "" {
		d.RequiredDelivery = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)\*?Cancel\s+Date:\s*([0-9/-]+)`); v != "" {
		d.CancelDate = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)Valid\s+From\s+Date:\s*([0-9/-]+)`); v != "" {
		d.ValidFromDate = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)(?:PO\s+Terms\s*\(Incoterms\)|Incoterms):\s*([A-Za-z0-9_-]+)`); v != "" {
		d.Incoterms = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)Ex-Factory\s+Date:\s*([0-9/-]+)`); v != "" {
		d.ExFactoryDate = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)Ex-Port\s+Date:\s*([0-9/-]+)`); v != "" {
		d.ExPortDate = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)ETA\s+TO\s+PORT:\s*([0-9/-]+)`); v != "" {
		d.ETAToPort = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)Delivery\s+Date:\s*([0-9/-]+)`); v != "" {
		d.DeliveryDate = v
	}
	if v := extractFirstMatch(seg.Content, `(?im)Port\s+of\s+Exit:\s*([^\n]+)`); v != "" {
		d.PortOfExit = strings.Join(strings.Fields(v), " ")
	}
	if v := extractFirstMatch(seg.Content, `(?im)Port\s+of\s+Entry:\s*([^\n]+)`); v != "" {
		d.PortOfEntry = strings.Join(strings.Fields(v), " ")
	}
	if v := extractFirstMatch(seg.Content, `(?im)Freight\s+Forwarder:\s*([^\n]+)`); v != "" {
		d.FreightForwarder = strings.Join(strings.Fields(v), " ")
	}
	if v := extractFirstMatch(seg.Content, `(?im)Ship\s+Mode:\s*([A-Za-z0-9_-]+)`); v != "" {
		d.ShipMode = v
	}
	return true
}

func extractGenericPageDetails(content, custPO, salesOrderNo, projectNo string) *buyerOrderDetails {
	d := &buyerOrderDetails{
		CustomerPONo: custPO,
		SalesOrderNo: salesOrderNo,
		ProjectNo:    projectNo,
		Accessories:  map[string]string{},
		PackingRules: []string{},
	}
	d.InWhseDate = extractFirstMatch(content, `(?im)IN\s+WHSE\s+([0-9/-]+)`)
	d.Season = extractFirstMatch(content, `(?im)IN\s+WHSE\s+[0-9/-]+\s+([A-Z]+\s+[0-9]{4})`, `(?im)SEASON:\s*([^\n]+?)(?:\s{2,}|$)`)
	d.SeasonCode = extractFirstMatch(content, `(?im)SEASON\s+CODE:\s*([0-9A-Za-z_-]+)`)
	d.ProgramNo = extractFirstMatch(content, `(?im)PROGRAM\s*#:\s*([0-9A-Za-z_-]+)`)
	d.CountryOfOrigin = extractFirstMatch(content, `(?im)COUNTRY\s+OF\s+ORIGIN:\s*([^\n]+?)(?:\s{2,}|DEPT:|$)`)
	d.Dept = extractFirstMatch(content, `(?im)DEPT(?:\s*#)?:\s*([0-9A-Za-z_-]+)`)
	d.SupplierNo = extractFirstMatch(content, `(?im)SUPPLIER\s*#:\s*([0-9A-Za-z_-]+)`)
	d.PLMNo = extractFirstMatch(content, `(?im)PLM\s*#:\s*([0-9A-Za-z_-]+)`)
	d.FactoryID = extractFirstMatch(content, `(?im)FACTORY\s+ID:\s*([0-9A-Za-z_-]+)`)
	d.Fineline = extractFirstMatch(content, `(?im)FINELINE:\s*([0-9A-Za-z_-]+)`)
	d.RetailPrice = extractFirstMatch(content, `(?im)RETAIL(?:\s+PRICE)?:\s*([\$€£]?[0-9.,]+)`)
	d.Customer = extractFirstMatch(content, `(?im)CUSTOMER:\s*([A-Za-z0-9 _-]+?)(?:\s{2,}|GOODS\s+SUPPLIER:|$)`)
	d.Buyer = extractFirstMatch(content, `(?im)BUYER:\s*([A-Za-z0-9 _-]+?)(?:\s{2,}|SHIP\s+TO:|$)`)
	d.BrandManager = extractFirstMatch(content, `(?im)BR(?:A)?ND\s+M(?:A)?N(?:A)?G(?:E)?R:\s*([A-Za-z0-9 _-]+?)(?:\s{2,}|PORT:|$)`)
	d.VendorCode = extractFirstMatch(content, `(?im)VENDOR(?:\s+CODE)?:\s*([^\n]+?)(?:\s{2,}(?:RETAIL:|$))`)
	d.GoodsSupplier = extractFirstMatch(content, `(?im)GOODS\s+SUPPLIER(?:\s+CODE)?:\s*([^\n]+?)(?:\s{2,}(?:REP\s+CODE:|$))`)
	d.ShipTo = extractFirstMatch(content, `(?im)SHIP\s+TO:\s*([^\n]+?)(?:\s{2,}(?:ITEM\s+DESC:|$))`)
	d.PortOfEntry = extractFirstMatch(content, `(?im)PORT:\s*([0-9A-Za-z_-]+)`)
	d.Warehouse = extractFirstMatch(content, `(?im)(?:WHSE|STORAGE\s+LOCATION):\s*([0-9A-Za-z_-]+)`)
	d.ItemDesc = extractFirstMatch(content, `(?im)ITEM\s+DESC(?:RIPTION)?:\s*([^\n]+)`)
	d.MABD = extractFirstMatch(content, `(?im)MABD:\s*([0-9/-]+)`)
	d.FabricSpec = extractFirstMatch(content, `(?im)FABRIC:\s*([^\n]+?)(?:\s{2,}|HTS\s+CODE|$)`)
	d.HTSCode = extractFirstMatch(content, `(?im)HTS\s+CODE(?:/CAT)?:\s*([0-9A-Za-z_.-]+)`)
	d.FabricContent = extractFirstMatch(content, `(?im)CONTENT:\s*([^\n]+?)(?:\s{2,}|DUTY:|$)`)
	d.FabricWeightGSM = extractFirstMatch(content, `(?im)WEIGHT:\s*([0-9]+\s*(?:G/M2|GSM|OZ))`)
	d.FabricCategory = extractFirstMatch(content, `(?im)FABRIC\s+CAT(?:EGORY)?:\s*([A-Za-z0-9_-]+)`)
	for _, kv := range []struct{ key, pat string }{
		{"MAIN_SIZE_COO", `(?im)MAIN/SIZE/COO:\s*([A-Za-z0-9_-]+)`},
		{"JOKER_TAG", `(?im)JOKER\s+TAG:\s*([A-Za-z0-9_-]+)`},
		{"SIZE_STRIP", `(?im)SIZE\s+STRIP:\s*([^\n]+?)(?:\s{2,}|[0-9]+\.\s|$)`},
		{"CARE_LABEL", `(?im)CARE\s+LABEL:\s*([A-Za-z0-9_-]+)`},
		{"POLYBAG", `(?im)(?:RFID\s+)?POLYBAG:\s*([^\n]+)`},
		{"POLYBAG_STICKER", `(?im)(?:RFID\s+)?POLYBAG\s+STICKER:\s*([A-Za-z0-9_-]+)`},
		{"CARTON_STICKER", `(?im)Carton\s+Sticker:\s*(YES|NO)`},
	} {
		if val := extractFirstMatch(content, kv.pat); val != "" {
			d.Accessories[kv.key] = val
		}
	}
	uContent := strings.ToUpper(content)
	switch {
	case strings.Contains(uContent, "SOLID COLOR/SOLID SIZE"), strings.Contains(uContent, "SOLID COLOR / SOLID SIZE"):
		d.PackingMode = "SOLID"
		d.BlisterMode = "SOLID_SIZE"
	case strings.Contains(uContent, "SOLID COLOR/ASSORTED SIZE"), strings.Contains(uContent, "SOLID COLOR / ASSORTED SIZE"):
		d.PackingMode = "ASSORTED_SIZE"
		d.BlisterMode = "SOLID_SIZE"
	}
	if bStr := extractFirstMatch(content, `(?im)PACK\s+([0-9]{1,2})\s+PCS\s+PER\s+POLYBAG`); bStr != "" {
		if bVal, err := strconv.Atoi(bStr); err == nil && bVal > 0 {
			d.PcsPerBlister = bVal
		}
	}
	if cStr := extractFirstMatch(content, `(?im)PACK\s+IN\s+([0-9]{1,3})\s*PC\s+CARTONS`); cStr != "" {
		if cVal, err := strconv.Atoi(cStr); err == nil && cVal > 0 {
			d.PcsPerCarton = cVal
		}
	}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		u := strings.ToUpper(trimmed)
		if strings.HasPrefix(u, "FOLDED ") ||
			strings.HasPrefix(u, "SIZES - ") ||
			strings.HasPrefix(u, "SIZES-") ||
			strings.HasPrefix(u, "PACK ") ||
			strings.HasPrefix(u, "EACH ") ||
			strings.Contains(u, "CARTON STICKER REQUIRED") {
			d.PackingRules = append(d.PackingRules, strings.Join(strings.Fields(trimmed), " "))
		}
	}
	return d
}

func extractGenericPOMaterials(ordinal int, d *buyerOrderDetails) []buyerBOMHint {
	if d == nil {
		return nil
	}
	hints := []buyerBOMHint{}
	if d.FabricSpec != "" {
		code := "PRIMARY-FABRIC"
		if m := regexp.MustCompile(`([A-Za-z0-9]{2,}#?[0-9A-Za-z_-]+)$`).FindStringSubmatch(strings.TrimSpace(d.FabricSpec)); len(m) == 2 {
			code = strings.ReplaceAll(m[1], "#", "-")
		}
		hints = append(hints, buyerBOMHint{
			Component:     "PO PRIMARY FABRIC",
			MaterialLabel: strings.TrimSpace(d.FabricSpec + " · " + d.FabricContent + " · " + d.FabricWeightGSM),
			SuggestedCode: code,
			Category:      "FABRIC",
			Section:       "PO Product Information",
			RawQuantity:   "0.000",
			QuantityState: "ZERO_UNVERIFIED",
			SourceOrdinal: ordinal,
			Page:          ordinal,
			Hint:          "Extracted from PO Product Information. Enter verified per-garment fabric consumption and UOM before staging.",
		})
	}
	for _, key := range []string{"MAIN_SIZE_COO", "JOKER_TAG", "SIZE_STRIP", "CARE_LABEL", "POLYBAG", "POLYBAG_STICKER"} {
		val := d.Accessories[key]
		if val == "" {
			continue
		}
		code := strings.Fields(val)[0]
		uc, ucNote := extractPrintedBOMUnitCost(val, "PO")
		hints = append(hints, buyerBOMHint{
			Component:     "PO ACCESSORY · " + strings.ReplaceAll(key, "_", " "),
			MaterialLabel: val,
			SuggestedCode: code,
			Category:      "TRIM",
			Section:       "PO Accessory Information",
			RawQuantity:   "1.000",
			UnitCost:      uc,
			UnitCostNote:  ucNote,
			QuantityState: "SOURCE_QUANTITY_UNVERIFIED",
			SourceOrdinal: ordinal,
			Page:          ordinal,
			Hint:          "Extracted from PO Accessory Information. Confirm per-garment/polybag ratio and unit (PCS).",
		})
	}
	return hints
}

var (
	pdfDrawingsCacheMu sync.RWMutex
	pdfDrawingsCache   = map[string][]buyerDrawing{}
)

// downscaleImageNearestRGB converts any Go image (including CMYK JPEGs) to clean RGB
// and smoothly downscales images larger than maxDim so browser data URLs stay fast & crisp.
func downscaleImageRGB(src image.Image, maxDim int) *image.RGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	dstW, dstH := srcW, srcH
	if maxDim > 0 && (srcW > maxDim || srcH > maxDim) {
		if srcW >= srcH {
			dstW = maxDim
			dstH = int(math.Round(float64(srcH) * float64(maxDim) / float64(srcW)))
		} else {
			dstH = maxDim
			dstW = int(math.Round(float64(srcW) * float64(maxDim) / float64(srcH)))
		}
		if dstW < 1 {
			dstW = 1
		}
		if dstH < 1 {
			dstH = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + int(float64(y)*yRatio)
		if sy >= b.Max.Y {
			sy = b.Max.Y - 1
		}
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + int(float64(x)*xRatio)
			if sx >= b.Max.X {
				sx = b.Max.X - 1
			}
			r, g, bl, a := src.At(sx, sy).RGBA()
			// Composite over white background if transparent so PNG sketches stay crisp
			if a < 0xffff {
				alpha := float64(a) / 65535.0
				r8 := uint8((float64(r>>8)*alpha + 255.0*(1.0-alpha)))
				g8 := uint8((float64(g>>8)*alpha + 255.0*(1.0-alpha)))
				b8 := uint8((float64(bl>>8)*alpha + 255.0*(1.0-alpha)))
				dst.SetRGBA(x, y, color.RGBA{R: r8, G: g8, B: b8, A: 255})
			} else {
				dst.SetRGBA(x, y, color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(bl >> 8), A: 255})
			}
		}
	}
	return dst
}

// normalizeDrawingBytes validates dimensions and converts oversized, PNG, or CMYK images
// into compact, color-accurate RGB JPEG data URLs so high-res Tech Pack sketches never get dropped.
func normalizeDrawingBytes(raw []byte, ext string) (dataURL string, w, h int, ok bool) {
	if len(raw) < 3500 {
		return "", 0, 0, false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 180 || cfg.Height < 140 {
		return "", 0, 0, false
	}
	if cfg.Width > cfg.Height*4 || cfg.Height > cfg.Width*4 {
		return "", 0, 0, false
	}
	isCMYK := cfg.ColorModel == color.CMYKModel
	// Fast path: already compact standard RGB JPEG within 1300px -> zero re-encoding overhead
	if format == "jpeg" && !isCMYK && len(raw) <= 320000 && cfg.Width <= 1300 && cfg.Height <= 1300 {
		return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw), cfg.Width, cfg.Height, true
	}
	// Fast path: compact PNG sketch <= 200KB within 1300px
	if format == "png" && len(raw) <= 200000 && cfg.Width <= 1300 && cfg.Height <= 1300 {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw), cfg.Width, cfg.Height, true
	}
	// Decode, convert CMYK/transparent to RGB, downscale to max 1200px, encode crisp JPEG (q=82)
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", 0, 0, false
	}
	rgb := downscaleImageRGB(img, 1200)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgb, &jpeg.Options{Quality: 82}); err != nil {
		return "", 0, 0, false
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), rgb.Bounds().Dx(), rgb.Bounds().Dy(), true
}

func drawingPagePriority(page int, title string) int {
	u := strings.ToUpper(title)
	score := 0
	if regexp.MustCompile(`DRAWING|SKETCH|OUTSIDE|INSIDE|FLAT|DIAGRAM|CALLOUT|CONSTRUCTION|ARTWORK|GRAPHIC|DETAIL|EMBROIDERY|PRINT|POCKET|WAISTBAND|STITCH`).MatchString(u) {
		score += 120
	}
	if regexp.MustCompile(`SUMMARY|ITEM CODE|IMAGE|TRIM|LABEL|PACKING|FOLDING|HANGTAG|HOW TO MEASURE|POM`).MatchString(u) {
		score += 75
	}
	if page <= 12 {
		score += 25
	}
	if regexp.MustCompile(`SAMPLE\s+COMMENT|SAMPLE\s+EVAL|MULTI\s+SAMPLE`).MatchString(u) {
		score -= 40
	}
	return score
}

func extractPDFDrawings(ctx context.Context, tx *sql.Tx, tenant string, src buyerSource, roleLabel string, maxOut int) []buyerDrawing {
	if src.Format != "PDF" || maxOut <= 0 {
		return nil
	}
	cacheKey := fmt.Sprintf("%s|%s|%s|%s|%d", tenant, src.ID, src.SHA256, roleLabel, maxOut)
	pdfDrawingsCacheMu.RLock()
	if cached, ok := pdfDrawingsCache[cacheKey]; ok {
		pdfDrawingsCacheMu.RUnlock()
		outCopy := make([]buyerDrawing, len(cached))
		copy(outCopy, cached)
		return outCopy
	}
	pdfDrawingsCacheMu.RUnlock()

	rawPDF, err := intake.LoadDocumentOriginal(ctx, tx, tenant, src.ID)
	if err != nil || len(rawPDF) == 0 {
		return nil
	}
	c, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "agiparel-drawings-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	pdfPath := filepath.Join(dir, "doc.pdf")
	if err = os.WriteFile(pdfPath, rawPDF, 0600); err != nil {
		return nil
	}

	pageTitles := map[int]string{}
	maxSegPage := 0
	collapseWS := regexp.MustCompile(`\s+`)
	for _, seg := range src.Segments {
		if seg.Kind == "PAGE" {
			pn := bomPageNumber(seg.Locator)
			if pn > maxSegPage {
				maxSegPage = pn
			}
			// Combine first 3 non-empty lines so multi-line PLM headers (e.g. Brand on line 1,
			// "Inside Drawing" / "Outside Drawing" / "Item Code Images" on line 2-3) are captured cleanly.
			lines := strings.Split(seg.Content, "\n")
			picked := []string{}
			for _, ln := range lines {
				clean := strings.TrimSpace(collapseWS.ReplaceAllString(ln, " "))
				if clean == "" {
					continue
				}
				if idx := strings.Index(clean, "In Work"); idx > 0 {
					clean = strings.TrimSpace(clean[:idx])
				}
				if idx := strings.Index(clean, "Fab.Ref"); idx > 0 {
					clean = strings.TrimSpace(clean[:idx])
				}
				if clean != "" {
					picked = append(picked, clean)
				}
				if len(picked) >= 3 || len(strings.Join(picked, " · ")) >= 72 {
					break
				}
			}
			titleText := strings.TrimSpace(strings.Join(picked, " · "))
			if len(titleText) > 96 {
				titleText = strings.TrimSpace(titleText[:96])
			}
			if pn > 0 && titleText != "" && pageTitles[pn] == "" {
				pageTitles[pn] = titleText
			}
		}
	}

	type rawImg struct {
		page     int
		seq      int
		priority int
		ext      string
		data     []byte
		hash     string
	}
	candidates := []rawImg{}
	hashCount := map[string]int{}

	// 1) Fast native embedded-image extraction (-all keeps JPEGs untouched -> 10x faster than -png)
	prefix := filepath.Join(dir, "img")
	if err = exec.CommandContext(c, "pdfimages", "-all", "-p", pdfPath, prefix).Run(); err == nil {
		if entries, rErr := os.ReadDir(dir); rErr == nil {
			imgFileRe := regexp.MustCompile(`^img-([0-9]+)-([0-9]+)\.(jpg|jpeg|png)$`)
			for _, e := range entries {
				m := imgFileRe.FindStringSubmatch(strings.ToLower(e.Name()))
				if len(m) != 4 {
					continue
				}
				page, _ := strconv.Atoi(m[1])
				seq, _ := strconv.Atoi(m[2])
				b, fErr := os.ReadFile(filepath.Join(dir, e.Name()))
				if fErr != nil || len(b) < 3500 {
					continue
				}
				sum := sha256.Sum256(b)
				h := hex.EncodeToString(sum[:])
				hashCount[h]++
				candidates = append(candidates, rawImg{
					page:     page,
					seq:      seq,
					priority: drawingPagePriority(page, pageTitles[page]),
					ext:      m[3],
					data:     b,
					hash:     h,
				})
			}
		}
	}

	// Prioritize actual construction drawings/sketches/trim images before generic pages & fit photos
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority > candidates[j].priority
		}
		if candidates[i].page != candidates[j].page {
			return candidates[i].page < candidates[j].page
		}
		return candidates[i].seq < candidates[j].seq
	})

	seenHash := map[string]bool{}
	out := []buyerDrawing{}
	for _, item := range candidates {
		// Filter repeated header/footer logos appearing on 3+ pages
		if hashCount[item.hash] >= 3 || seenHash[item.hash] {
			continue
		}
		dataURL, w, h, ok := normalizeDrawingBytes(item.data, item.ext)
		if !ok {
			continue
		}
		seenHash[item.hash] = true
		title := fmt.Sprintf("%s · Page %d", roleLabel, item.page)
		if t := pageTitles[item.page]; t != "" && !strings.Contains(strings.ToUpper(t), "CONFIRMED SALES ORDER") {
			title = fmt.Sprintf("%s (p.%d): %s", roleLabel, item.page, t)
		} else if roleLabel == "PO" {
			title = fmt.Sprintf("PO Product Sketch (Page %d)", item.page)
		}
		out = append(out, buyerDrawing{
			DocumentID: src.ID,
			Title:      title,
			Source:     src.Filename,
			Page:       item.page,
			Width:      w,
			Height:     h,
			DataURL:    dataURL,
			SHA256:     item.hash[:16],
		})
		if len(out) >= maxOut {
			break
		}
	}

	// 2) Vector CAD fallback: if pdfimages found < 2 usable drawings (e.g., Illustrator/Gerber vector PDF),
	// render key drawing/sketch/summary pages via pdftoppm so diagrams are ALWAYS visible in-situ.
	if len(out) < 2 {
		renderPages := []int{}
		seenPage := map[int]bool{}
		for _, d := range out {
			seenPage[d.Page] = true
		}
		// Pick highest-priority diagram/sketch/summary pages first
		type pageScore struct {
			page  int
			score int
		}
		psList := []pageScore{}
		for p, t := range pageTitles {
			if seenPage[p] {
				continue
			}
			sc := drawingPagePriority(p, t)
			if sc >= 75 || p == 1 {
				psList = append(psList, pageScore{page: p, score: sc})
			}
		}
		sort.SliceStable(psList, func(i, j int) bool {
			if psList[i].score != psList[j].score {
				return psList[i].score > psList[j].score
			}
			return psList[i].page < psList[j].page
		})
		for _, ps := range psList {
			renderPages = append(renderPages, ps.page)
			if len(renderPages) >= 4 {
				break
			}
		}
		if len(renderPages) == 0 {
			limit := 3
			if maxSegPage > 0 && maxSegPage < limit {
				limit = maxSegPage
			}
			for p := 1; p <= limit; p++ {
				if !seenPage[p] {
					renderPages = append(renderPages, p)
				}
			}
		}
		for _, p := range renderPages {
			if len(out) >= maxOut {
				break
			}
			outPrefix := filepath.Join(dir, fmt.Sprintf("page-%d", p))
			if exec.CommandContext(c, "pdftoppm", "-jpeg", "-r", "120", "-f", strconv.Itoa(p), "-l", strconv.Itoa(p), pdfPath, outPrefix).Run() != nil {
				continue
			}
			matches, _ := filepath.Glob(outPrefix + "*.jpg")
			for _, mp := range matches {
				b, rErr := os.ReadFile(mp)
				if rErr != nil {
					continue
				}
				dataURL, w, h, ok := normalizeDrawingBytes(b, "jpg")
				if !ok {
					continue
				}
				sum := sha256.Sum256(b)
				hHex := hex.EncodeToString(sum[:])
				title := fmt.Sprintf("%s Page %d", roleLabel, p)
				if t := pageTitles[p]; t != "" {
					title = fmt.Sprintf("%s (p.%d): %s", roleLabel, p, t)
				}
				out = append(out, buyerDrawing{
					DocumentID: src.ID,
					Title:      title,
					Source:     src.Filename,
					Page:       p,
					Width:      w,
					Height:     h,
					DataURL:    dataURL,
					SHA256:     hHex[:16],
				})
				break
			}
		}
	}

	pdfDrawingsCacheMu.Lock()
	if len(pdfDrawingsCache) > 32 {
		pdfDrawingsCache = map[string][]buyerDrawing{}
	}
	cachedCopy := make([]buyerDrawing, len(out))
	copy(cachedCopy, out)
	pdfDrawingsCache[cacheKey] = cachedCopy
	pdfDrawingsCacheMu.Unlock()
	return out
}

// handleDocumentDrawings serves Tech Pack / PO diagrams & construction sketches in-situ
// for Module 02, Costing & Buyer Quote, Operation Bulletin, and any other planning screen.
// GET /api/v1/documents/drawings?document_id=DOC-... | ?style=SWBS9064 [&po=...] [&limit=10]
func (s *EdgeServer) handleDocumentDrawings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	writeDrawingsJSON := func(payload map[string]any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(payload)
	}
	docID := strings.TrimSpace(r.URL.Query().Get("document_id"))
	style := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style")))
	if style == "" {
		style = strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style_code")))
	}
	poNum := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("po")))
	limit := 10
	if lv, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit"))); err == nil && lv > 0 {
		if lv > 16 {
			lv = 16
		}
		limit = lv
	}

	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	resolvedID := ""
	if validDocSourceID(docID) {
		resolvedID = docID
	} else if style != "" || poNum != "" {
		// Find the best matching uploaded PDF (preferring Tech Pack over PO) for this style or PO
		styleCompact := regexp.MustCompile(`[^A-Z0-9]+`).ReplaceAllString(style, "")
		rows, qErr := tx.QueryContext(ctx, `
			SELECT d.id, d.filename
			FROM document_sources_v65 d
			JOIN document_jobs_v65 j ON j.tenant_id=d.tenant_id AND j.document_id=d.id
			WHERE d.tenant_id=$1 AND UPPER(d.format)='PDF' AND j.status IN ('EXTRACTED','PARTIAL')
			ORDER BY d.captured_at DESC
			LIMIT 80`, tenant)
		if qErr == nil {
			type docCand struct {
				id       string
				filename string
				score    int
			}
			cands := []docCand{}
			for rows.Next() {
				var id, fname string
				if rows.Scan(&id, &fname) != nil {
					continue
				}
				u := strings.ToUpper(fname)
				uCompact := regexp.MustCompile(`[^A-Z0-9]+`).ReplaceAllString(u, "")
				sc := 0
				if style != "" && (strings.Contains(u, style) || (len(styleCompact) >= 4 && strings.Contains(uCompact, styleCompact))) {
					sc += 100
				}
				if poNum != "" && strings.Contains(u, poNum) {
					sc += 40
				}
				if sc > 0 {
					if strings.Contains(u, "TECH") || strings.Contains(u, "TECK") || strings.Contains(u, "SPEC") || strings.Contains(u, "BOM") {
						sc += 50
					}
					cands = append(cands, docCand{id: id, filename: fname, score: sc})
				}
			}
			rows.Close()
			if len(cands) > 0 {
				sort.SliceStable(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
				resolvedID = cands[0].id
			}
		}
		// Fallback: search inside extracted PDF segment text for the style code (when filename doesn't contain it)
		if resolvedID == "" && style != "" {
			var foundID string
			if tx.QueryRowContext(ctx, `
				SELECT d.id
				FROM document_sources_v65 d
				JOIN document_segments_v65 s ON s.tenant_id=d.tenant_id AND s.document_id=d.id
				WHERE d.tenant_id=$1 AND UPPER(d.format)='PDF' AND UPPER(s.content) LIKE '%' || $2 || '%'
				ORDER BY (CASE WHEN UPPER(d.filename) LIKE '%TECH%' OR UPPER(d.filename) LIKE '%TECK%' OR UPPER(d.filename) LIKE '%SPEC%' THEN 0 ELSE 1 END), d.captured_at DESC
				LIMIT 1`, tenant, style).Scan(&foundID) == nil {
				resolvedID = foundID
			}
		}
	}

	if resolvedID == "" {
		writeDrawingsJSON(map[string]any{
			"ok":          true,
			"style_code":  style,
			"document_id": "",
			"filename":    "",
			"drawings":    []buyerDrawing{},
		})
		return
	}

	src, err := readBuyerSource(ctx, tx, tenant, resolvedID)
	if err != nil {
		writeDrawingsJSON(map[string]any{
			"ok":          true,
			"style_code":  style,
			"document_id": resolvedID,
			"filename":    "",
			"drawings":    []buyerDrawing{},
		})
		return
	}
	roleLabel := "Tech Pack"
	if strings.Contains(strings.ToUpper(src.Filename), "PO") && !strings.Contains(strings.ToUpper(src.Filename), "TECH") && !strings.Contains(strings.ToUpper(src.Filename), "TECK") {
		roleLabel = "PO"
	}
	drawings := extractPDFDrawings(ctx, tx, tenant, src, roleLabel, limit)
	if drawings == nil {
		drawings = []buyerDrawing{}
	}
	writeDrawingsJSON(map[string]any{
		"ok":          true,
		"style_code":  style,
		"document_id": src.ID,
		"filename":    src.Filename,
		"drawings":    drawings,
	})
}

func readExistingBuyerDrafts(ctx context.Context, tx *sql.Tx, tenant, poDocID, bomDocID string) []buyerSavedDraft {
	rows, err := intake.ListBuyerDrafts(ctx, tx, tenant, poDocID, bomDocID)
	if err != nil {
		return nil
	}
	out := make([]buyerSavedDraft, 0, len(rows))
	for _, r := range rows {
		d := buyerSavedDraft{
			HandoffID: r.HandoffID, IntakeID: r.IntakeID, PONumber: r.PONumber,
			StyleCode: r.StyleCode, OrderedQty: r.OrderedQty, SourceDigest: r.SourceDigest,
			ReviewedBy: r.ReviewedBy, ReviewNote: r.ReviewNote, CapturedAt: r.CapturedAt,
		}
		var savedReq buyerReviewRequest
		if json.Unmarshal(r.RawMapping, &savedReq) == nil {
			d.SKUs = savedReq.SKUs
			d.Materials = savedReq.Materials
		}
		out = append(out, d)
	}
	return out
}

func findConflictingBuyerDraft(ctx context.Context, tx *sql.Tx, tenant, poDocID, poNumber, newDigest string) (*buyerSavedDraft, error) {
	r, err := intake.FindConflictingBuyerDraft(ctx, tx, tenant, poDocID, poNumber, newDigest)
	if err != nil || r == nil {
		return nil, err
	}
	d := buyerSavedDraft{
		HandoffID: r.HandoffID, IntakeID: r.IntakeID, PONumber: r.PONumber,
		StyleCode: r.StyleCode, OrderedQty: r.OrderedQty, SourceDigest: r.SourceDigest,
		ReviewedBy: r.ReviewedBy, ReviewNote: r.ReviewNote, CapturedAt: r.CapturedAt,
	}
	var savedReq buyerReviewRequest
	if json.Unmarshal(r.RawMapping, &savedReq) == nil {
		d.SKUs = savedReq.SKUs
		d.Materials = savedReq.Materials
	}
	return &d, nil
}

func computeBuyerDraftDiffs(saved buyerSavedDraft, current buyerReviewRequest) []buyerFieldDiff {
	diffs := []buyerFieldDiff{}
	if saved.StyleCode != current.StyleCode {
		diffs = append(diffs, buyerFieldDiff{
			Scope:          "Order Header",
			Key:            "Style Code",
			ColleagueValue: saved.StyleCode,
			YourValue:      current.StyleCode,
		})
	}
	savedSKUs := map[string]buyerSKU{}
	skuKeys := []string{}
	seenKey := map[string]bool{}
	for _, s := range saved.SKUs {
		k := s.Color + " · Size " + s.Size
		savedSKUs[k] = s
		if !seenKey[k] {
			seenKey[k] = true
			skuKeys = append(skuKeys, k)
		}
	}
	currSKUs := map[string]buyerSKU{}
	for _, s := range current.SKUs {
		k := s.Color + " · Size " + s.Size
		currSKUs[k] = s
		if !seenKey[k] {
			seenKey[k] = true
			skuKeys = append(skuKeys, k)
		}
	}
	for _, k := range skuKeys {
		a, okA := savedSKUs[k]
		b, okB := currSKUs[k]
		switch {
		case okA && !okB:
			diffs = append(diffs, buyerFieldDiff{Scope: "SKU Line", Key: k, ColleagueValue: fmt.Sprintf("%d pcs (UPC: %s)", a.Quantity, emptyDash(a.UPC)), YourValue: "Removed / Missing"})
		case !okA && okB:
			diffs = append(diffs, buyerFieldDiff{Scope: "SKU Line", Key: k, ColleagueValue: "Not present", YourValue: fmt.Sprintf("%d pcs (UPC: %s)", b.Quantity, emptyDash(b.UPC))})
		case a.Quantity != b.Quantity || a.UPC != b.UPC || a.SourceOrdinal != b.SourceOrdinal:
			diffs = append(diffs, buyerFieldDiff{
				Scope:          "SKU Line",
				Key:            k,
				ColleagueValue: fmt.Sprintf("%d pcs · UPC %s (src #%d)", a.Quantity, emptyDash(a.UPC), a.SourceOrdinal),
				YourValue:      fmt.Sprintf("%d pcs · UPC %s (src #%d)", b.Quantity, emptyDash(b.UPC), b.SourceOrdinal),
			})
		}
	}
	savedBOM := map[string]buyerMaterial{}
	bomKeys := []string{}
	seenBOM := map[string]bool{}
	for _, m := range saved.Materials {
		k := m.Category + " · " + m.SKU
		savedBOM[k] = m
		if !seenBOM[k] {
			seenBOM[k] = true
			bomKeys = append(bomKeys, k)
		}
	}
	currBOM := map[string]buyerMaterial{}
	for _, m := range current.Materials {
		k := m.Category + " · " + m.SKU
		currBOM[k] = m
		if !seenBOM[k] {
			seenBOM[k] = true
			bomKeys = append(bomKeys, k)
		}
	}
	for _, k := range bomKeys {
		a, okA := savedBOM[k]
		b, okB := currBOM[k]
		switch {
		case okA && !okB:
			diffs = append(diffs, buyerFieldDiff{Scope: "BOM Material", Key: k, ColleagueValue: fmt.Sprintf("%s %s", a.PerGarment, a.UOM), YourValue: "Removed / Missing"})
		case !okA && okB:
			diffs = append(diffs, buyerFieldDiff{Scope: "BOM Material", Key: k, ColleagueValue: "Not present", YourValue: fmt.Sprintf("%s %s", b.PerGarment, b.UOM)})
		case a.PerGarment != b.PerGarment || !strings.EqualFold(a.UOM, b.UOM) || a.SourceOrdinal != b.SourceOrdinal:
			diffs = append(diffs, buyerFieldDiff{
				Scope:          "BOM Material",
				Key:            k,
				ColleagueValue: fmt.Sprintf("%s %s (src #%d)", a.PerGarment, a.UOM, a.SourceOrdinal),
				YourValue:      fmt.Sprintf("%s %s (src #%d)", b.PerGarment, b.UOM, b.SourceOrdinal),
			})
		}
	}
	return diffs
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "none"
	}
	return s
}

func readBuyerSource(ctx context.Context, tx *sql.Tx, tenant, id string) (buyerSource, error) {
	var out buyerSource
	if !validDocSourceID(id) {
		return out, errors.New("invalid document ID")
	}
	row, err := intake.LoadBuyerSource(ctx, tx, tenant, id)
	if err != nil {
		return out, err
	}
	out = buyerSource{
		ID: row.ID, Filename: row.Filename, SHA256: row.SHA256,
		Format: row.Format, Status: row.Status, Truncated: row.Truncated,
		Segments: make([]buyerEvidence, 0, len(row.Segments)),
	}
	for _, seg := range row.Segments {
		out.Segments = append(out.Segments, buyerEvidence{
			Ordinal: seg.Ordinal, Kind: seg.Kind, Locator: seg.Locator, Content: seg.Content,
		})
	}
	return out, nil
}

func buyerCSV(header []string, rows [][]string) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write(r); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}
func prepareBuyerSubmission(req buyerReviewRequest, po, bom buyerSource) (sourceSubmission, error) {
	if !req.Acknowledged || len(strings.TrimSpace(req.ReviewNote)) < 8 || len(req.ReviewNote) > 1000 {
		return sourceSubmission{}, errors.New("Confirm review and describe how buyer facts were checked (8–1000 characters)")
	}
	if len(req.SKUs) < 1 || len(req.SKUs) > 2000 || len(req.Materials) < 1 || len(req.Materials) > 2000 {
		return sourceSubmission{}, errors.New("Add at least one PO SKU and material; maximum 2000 each")
	}
	poOrd, bomOrd := map[int]bool{}, map[int]bool{}
	for _, s := range po.Segments {
		poOrd[s.Ordinal] = true
	}
	for _, s := range bom.Segments {
		bomOrd[s.Ordinal] = true
	}
	poRows := [][]string{}
	bomRows := [][]string{}
	for i, x := range req.SKUs {
		if x.SourceOrdinal < 0 || (x.SourceOrdinal > 0 && !poOrd[x.SourceOrdinal]) {
			return sourceSubmission{}, fmt.Errorf("PO row %d cites an unavailable source segment", i+1)
		}
		poRows = append(poRows, []string{req.PONumber, req.StyleCode, x.Color, x.Size, strconv.FormatInt(x.Quantity, 10), x.UPC})
	}
	colorQty := map[string]int64{}
	for _, sk := range req.SKUs {
		colorQty[strings.ToUpper(strings.TrimSpace(sk.Color))] += sk.Quantity
	}
	seenColorBOM := map[string]bool{}
	seenCSVBOM := map[string]bool{}
	hasColorBOM := false
	for i, x := range req.Materials {
		if x.SourceOrdinal < 0 || (x.SourceOrdinal > 0 && !bomOrd[x.SourceOrdinal]) {
			return sourceSubmission{}, fmt.Errorf("BOM row %d cites an unavailable source segment", i+1)
		}
		if x.StyleCode != "" && x.StyleCode != req.StyleCode {
			return sourceSubmission{}, fmt.Errorf("BOM row %d belongs to a different style", i+1)
		}
		colKey := strings.ToUpper(strings.TrimSpace(x.ColorCode))
		if colKey != "" {
			hasColorBOM = true
		}
		cKey := colKey + "\x00" + strings.TrimSpace(x.SKU) + "\x00" + strings.ToUpper(strings.TrimSpace(x.Category)) + "\x00" + strings.ToUpper(strings.TrimSpace(x.UOM))
		if seenColorBOM[cKey] {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: duplicate color/material/category/UOM", i+1)
		}
		seenColorBOM[cKey] = true
		csvKey := strings.TrimSpace(x.SKU) + "\x00" + strings.ToUpper(strings.TrimSpace(x.Category)) + "\x00" + strings.ToUpper(strings.TrimSpace(x.UOM))
		if !hasColorBOM || !seenCSVBOM[csvKey] {
			seenCSVBOM[csvKey] = true
			bomRows = append(bomRows, []string{req.StyleCode, x.SKU, x.Category, x.PerGarment, x.UOM})
		}
	}
	rawPO, err := buyerCSV([]string{"po_number", "style_code", "color_code", "size_code", "ordered_qty", "upc"}, poRows)
	if err != nil {
		return sourceSubmission{}, err
	}
	rawBOM, err := buyerCSV([]string{"style_code", "material_sku", "category", "qty_per_garment", "uom"}, bomRows)
	if err != nil {
		return sourceSubmission{}, err
	}
	sub, err := parseIntake(rawPO, rawBOM, "reviewed-PO-"+po.ID+".csv", "reviewed-BOM-"+bom.ID+".csv")
	if err != nil {
		return sourceSubmission{}, err
	}
	if hasColorBOM {
		colorMats := make([]intakeMaterial, 0, len(req.Materials))
		hasFabric := false
		for i, x := range req.Materials {
			sku := strings.TrimSpace(x.SKU)
			if err = checkCode("material SKU", sku, 128); err != nil {
				return sourceSubmission{}, fmt.Errorf("BOM row %d: %w", i+2, err)
			}
			cat := strings.ToUpper(strings.TrimSpace(x.Category))
			if cat != "FABRIC" && cat != "TRIM" {
				return sourceSubmission{}, fmt.Errorf("BOM row %d: category must be FABRIC or TRIM", i+2)
			}
			if cat == "FABRIC" {
				hasFabric = true
			}
			unit, uErr := canonicalBuyerUOM(x.UOM)
			if uErr != nil {
				return sourceSubmission{}, fmt.Errorf("BOM row %d: %w", i+2, uErr)
			}
			rateVal, rErr := strconv.ParseFloat(strings.TrimSpace(x.PerGarment), 64)
			if rErr != nil || math.IsNaN(rateVal) || math.IsInf(rateVal, 0) || rateVal <= 0 || rateVal > 1000000 {
				return sourceSubmission{}, fmt.Errorf("BOM row %d: invalid positive consumption", i+2)
			}
			milli := math.Round(rateVal * 1000)
			if math.Abs(rateVal*1000-milli) > 0.000001 || milli < 1 {
				return sourceSubmission{}, fmt.Errorf("BOM row %d: maximum 3 decimal places, minimum 0.001", i+2)
			}
			q := sub.Report.OrderedQty
			if cq := colorQty[strings.ToUpper(strings.TrimSpace(x.ColorCode))]; cq > 0 {
				q = cq
			}
			reqMilli := int64(milli) * q
			colorMats = append(colorMats, intakeMaterial{
				ColorCode:      strings.TrimSpace(x.ColorCode),
				SKU:            sku,
				Category:       cat,
				Description:    strings.TrimSpace(x.Description),
				SupplierName:   strings.TrimSpace(x.SupplierName),
				PerGarment:     fmt.Sprintf("%.3f", float64(milli)/1000),
				UOM:            unit,
				AllowanceValue: strings.TrimSpace(x.AllowanceValue),
				AllowanceMode:  strings.TrimSpace(x.AllowanceMode),
				UnitCost:       strings.TrimSpace(x.UnitCost),
				Required:       fmt.Sprintf("%d.%03d", reqMilli/1000, reqMilli%1000),
			})
		}
		if !hasFabric {
			return sourceSubmission{}, errors.New("BOM must contain at least one FABRIC requirement")
		}
		sub.Report.Materials = colorMats
	}
	h := sha256.New()
	for _, v := range []string{"AGIPAREL-BUYER-REVIEW-V65C1", po.SHA256, bom.SHA256} {
		_, _ = h.Write([]byte(v))
		_, _ = h.Write([]byte{0})
	}
	_, _ = h.Write(rawPO)
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(rawBOM)
	refs, _ := json.Marshal(struct {
		PO  []buyerSKU      `json:"po"`
		BOM []buyerMaterial `json:"bom"`
	}{req.SKUs, req.Materials})
	_, _ = h.Write(refs)
	sub.Report.SourceSHA256 = hex.EncodeToString(h.Sum(nil))
	sub.Report.Origin = "REVIEWED_DOCUMENT_MAPPING"
	sub.Report.Holds = append(sub.Report.Holds, "Rows were transcribed or corrected by a developer/operator; source links do not prove buyer approval")
	return sub, nil
}
func (s *EdgeServer) handleBuyerReview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	var req buyerReviewRequest
	rfqMode := false
	var rfqBuyer, rfqShipDate, rfqColors, rfqTargetFOB string
	var rfqQty int64
	if r.Method == http.MethodGet {
		req.PODocumentID = strings.TrimSpace(r.URL.Query().Get("po_document_id"))
		req.BOMDocumentID = strings.TrimSpace(r.URL.Query().Get("bom_document_id"))
		rfqMode = strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("mode")), "rfq")
		if rfqMode && req.PODocumentID == "" && validDocSourceID(req.BOMDocumentID) {
			// Prospect / RFQ Assessment (Tech Pack Only — Pre-PO): use the Tech Pack as sole source
			req.PODocumentID = req.BOMDocumentID
		}
		rfqBuyer = strings.TrimSpace(r.URL.Query().Get("rfq_buyer"))
		rfqShipDate = strings.TrimSpace(r.URL.Query().Get("rfq_ship_date"))
		rfqColors = strings.TrimSpace(r.URL.Query().Get("rfq_colors"))
		rfqTargetFOB = strings.TrimSpace(r.URL.Query().Get("rfq_target_fob"))
		if qv, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("rfq_qty")), 10, 64); err == nil && qv > 0 {
			rfqQty = qv
		}
	} else {
		if !candidateJSONBody(w, r, 220000, &req) {
			return
		}
		if req.PODocumentID == "" && validDocSourceID(req.BOMDocumentID) {
			req.PODocumentID = req.BOMDocumentID
		}
	}
	if !validDocSourceID(req.PODocumentID) || !validDocSourceID(req.BOMDocumentID) {
		http.Error(w, "Choose two original uploaded source documents (or select a Tech Pack in Prospect / RFQ mode)", 400)
		return
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	defer tx.Rollback()
	po, err := readBuyerSource(ctx, tx, tenant, req.PODocumentID)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Buyer PO source not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "Buyer PO is not extractable", 409)
		return
	}
	bom := po
	if req.PODocumentID != req.BOMDocumentID {
		bom, err = readBuyerSource(ctx, tx, tenant, req.BOMDocumentID)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "BOM source not found", 404)
			return
		}
		if err != nil {
			http.Error(w, "BOM source is not extractable", 409)
			return
		}
	}
	if r.Method == http.MethodGet {
		opts, _, issues := detectBuyerOptions(po.Segments)
		_, mats, bomIssues := detectBuyerOptions(bom.Segments)
		techHints, techCoverage, techIssues := detectTechPackBOM(bom.Segments)
		var drawings []buyerDrawing
		if req.BOMDocumentID == req.PODocumentID {
			drawings = extractPDFDrawings(ctx, tx, tenant, bom, "Tech Pack", 10)
		} else {
			drawings = extractPDFDrawings(ctx, tx, tenant, po, "PO", 4)
			drawings = append(drawings, extractPDFDrawings(ctx, tx, tenant, bom, "Tech Pack", 10)...)
		}
		existingDrafts := readExistingBuyerDrafts(ctx, tx, tenant, po.ID, bom.ID)
		issues = append(issues, bomIssues...)
		issues = append(issues, techIssues...)
		if po.Truncated || bom.Truncated {
			issues = append(issues, "Only the first 1200 segments from each source were assessed; inspect originals for omitted content")
		}
		if po.Status == "PARTIAL" || bom.Status == "PARTIAL" {
			issues = append(issues, "A source was only partially extracted; manual verification is essential")
		}
		suppliers, supplierBySKU := intake.ListBuyerSuppliers(ctx, tx, tenant)
		// Generically backfill garment ItemDesc from Tech Pack Summary when PO omits it
		bomTextAll := joinSegmentText(bom.Segments)
		bomDesc := extractFirstMatch(bomTextAll, `(?im)Description\s*:[ \t]*([^\n]{3,120})`, `(?im)STYLE\s+DESC(?:RIPTION)?\s*:[ \t]*([^\n]{3,120})`)
		if bomDesc != "" {
			for i := range opts {
				if opts[i].Details != nil && strings.TrimSpace(opts[i].Details.ItemDesc) == "" {
					opts[i].Details.ItemDesc = strings.TrimSpace(bomDesc)
				}
			}
		}
		tpProfile := extractTechPackInquiryProfile(bom, techHints, opts)
		if rfqMode {
			// Synthesize a rich Tech Pack Inquiry option populated from the ACTUAL Tech Pack contents
			// (Buyer/Brand, Style, Season, Fabric Ref/Content/GSM, Real Colorways, Real Graded Sizes, Drawings, Alerts, Pre-OB).
			// Explicit user overrides (rfq_buyer, rfq_colors, rfq_qty, rfq_ship_date) take precedence ONLY when provided.
			styleCode := tpProfile.StyleCode
			buyerName := rfqBuyer
			if buyerName == "" {
				buyerName = tpProfile.Buyer
			}
			if buyerName == "" {
				buyerName = "Buyer / Brand (enter above)"
			}
			totalQty := rfqQty
			perPieceBasis := false
			if totalQty <= 0 && tpProfile.EstimatedQty > 0 {
				totalQty = tpProfile.EstimatedQty
			}
			colors := []string{}
			if rfqColors != "" {
				for _, part := range strings.Split(rfqColors, ",") {
					c := strings.ToUpper(strings.TrimSpace(part))
					if c != "" {
						colors = append(colors, c)
					}
				}
			}
			if len(colors) == 0 && len(tpProfile.Colors) > 0 {
				colors = append(colors, tpProfile.Colors...)
			}
			if len(colors) == 0 {
				colors = []string{"COLOR-1"}
			}
			sizes := []string{}
			if len(tpProfile.Sizes) > 0 {
				sizes = append(sizes, tpProfile.Sizes...)
			} else if regexp.MustCompile(`(?i)\b(PANT|TROUSER|JEAN|DENIM|SHORT|CHINO|BOTTOM)\b`).MatchString(tpProfile.ItemDesc + " " + bomDesc + " " + bom.Filename) {
				sizes = []string{"30", "32", "34", "36"}
			} else {
				sizes = []string{"S", "M", "L", "XL"}
			}
			var skus []buyerSKU
			if totalQty <= 0 {
				// Per-garment (1 pc) Tech Pack costing basis: NEVER fabricate a fake 5,000 pcs PO volume.
				// Use 1 pc at the base/sample size per colorway so BOM & Costing compute clean per-piece cost.
				perPieceBasis = true
				baseSize := sizes[len(sizes)/2]
				skus = make([]buyerSKU, 0, len(colors))
				for _, col := range colors {
					skus = append(skus, buyerSKU{
						Color:         col,
						Size:          baseSize,
						Quantity:      1,
						UnitCost:      rfqTargetFOB,
						SourceOrdinal: 1,
					})
				}
				totalQty = int64(len(skus))
			} else {
				skus = make([]buyerSKU, 0, len(colors)*len(sizes))
				slotCount := int64(len(colors) * len(sizes))
				baseSlot := totalQty / slotCount
				rem := totalQty - baseSlot*slotCount
				idx := 0
				for _, col := range colors {
					for _, sz := range sizes {
						q := baseSlot
						if idx == 0 {
							q += rem
						}
						idx++
						if q <= 0 {
							q = 1
						}
						skus = append(skus, buyerSKU{
							Color:         col,
							Size:          sz,
							Quantity:      q,
							UnitCost:      rfqTargetFOB,
							SourceOrdinal: 1,
						})
					}
				}
			}
			shipDate := rfqShipDate
			if shipDate == "" {
				shipDate = tpProfile.TargetShipDate
			}
			rfqPO := "INQ-" + strings.ToUpper(styleCode)
			if len(rfqPO) > 48 {
				rfqPO = rfqPO[:48]
			}
			itemDesc := tpProfile.ItemDesc
			if itemDesc == "" {
				itemDesc = bomDesc
			}
			fabSpec := strings.TrimSpace(strings.Join([]string{tpProfile.FabricRef, tpProfile.FabricContent, tpProfile.FabricGSM}, " · "))
			fabSpec = strings.Trim(fabSpec, " ·")
			rfqOpt := buyerOrderOption{
				PONumber:  rfqPO,
				StyleCode: strings.ToUpper(styleCode),
				SKUs:      skus,
				Details: &buyerOrderDetails{
					CustomerPONo:    rfqPO,
					BuyerStyleNo:    strings.ToUpper(styleCode),
					Customer:        buyerName,
					Buyer:           buyerName,
					Season:          tpProfile.Season,
					ItemDesc:        itemDesc,
					ExFactoryDate:   shipDate,
					UnitCost:        rfqTargetFOB,
					FabricSpec:      fabSpec,
					FabricWeightGSM: tpProfile.FabricGSM,
					FabricContent:   tpProfile.FabricContent,
				},
			}
			opts = []buyerOrderOption{rfqOpt}
			qtyNote := fmt.Sprintf("%d pcs", totalQty)
			if perPieceBasis {
				qtyNote = "1 pc/colorway (per-garment costing basis)"
			}
			issues = append([]string{fmt.Sprintf("Tech Pack Inquiry (%s): extracted Buyer/Brand=%s, Style=%s, %d color(s), %d size(s), %s from %s.", rfqPO, buyerName, styleCode, len(colors), len(sizes), qtyNote, bom.Filename)}, issues...)
		}
		reconcileFlags := buildBuyerReconciliationFlags(opts, techHints, po, bom)
		preOBHints, obSpecProfile := buildBuyerPreOBHintsWithProfile(ctx, tx, tenant, opts, techHints, po, bom)
		// Synchronously load ALL shared server WIP drafts for this exact (po.ID, bom.ID) pair so
		// PostgreSQL is ALWAYS the single source of truth across all collaborating users (dev, dev1, etc.)
		// with zero localStorage split-brain or async overwrite races.
		sharedWorkDrafts := map[string]any{}
		if wdRows, wdErr := tx.QueryContext(ctx, `
			SELECT po_document_id, bom_document_id, po_number, payload, updated_by, updated_at
			FROM buyer_work_drafts_v56
			WHERE tenant_id=$1 AND po_document_id=$2 AND bom_document_id=$3
			ORDER BY updated_at DESC`, tenant, po.ID, bom.ID); wdErr == nil {
			for wdRows.Next() {
				var dPO, dBOM, dNum, dBy string
				var dPayload []byte
				var dAt time.Time
				if wdRows.Scan(&dPO, &dBOM, &dNum, &dPayload, &dBy, &dAt) == nil && len(dPayload) > 0 {
					sharedWorkDrafts[dNum] = map[string]any{
						"po_document_id":  dPO,
						"bom_document_id": dBOM,
						"po_number":       dNum,
						"payload":         json.RawMessage(dPayload),
						"updated_by":      dBy,
						"updated_at":      dAt,
					}
				}
			}
			wdRows.Close()
		}

		// When moving from Option 1 (Tech Pack Inquiry) to Option 2 (Buyer PO Arrived),
		// fetch the latest persisted Tech Pack Inquiry BOM/work draft so all laborious per-piece
		// inputs (rates, wastage %, unit costs, suppliers, custom items) carry over automatically.
		var tpInquiryDraft any
		if !rfqMode {
			styleProbe := strings.ToUpper(strings.TrimSpace(tpProfile.StyleCode))
			if len(opts) > 0 && strings.TrimSpace(opts[0].StyleCode) != "" {
				styleProbe = strings.ToUpper(strings.TrimSpace(opts[0].StyleCode))
			}
			var dPO, dBOM, dNum, dBy string
			var dPayload []byte
			var dAt time.Time
			qErr := tx.QueryRowContext(ctx, `
				SELECT po_document_id, bom_document_id, po_number, payload, updated_by, updated_at
				FROM buyer_work_drafts_v56
				WHERE tenant_id=$1
				  AND (
				    (po_document_id=$2 AND bom_document_id=$2)
				    OR ($3 <> '' AND (UPPER(po_number)='INQ-' || $3 OR (UPPER(COALESCE(payload->>'style_code',''))=$3 AND UPPER(po_number) LIKE 'INQ-%')))
				  )
				ORDER BY updated_at DESC
				LIMIT 1`, tenant, bom.ID, styleProbe).Scan(&dPO, &dBOM, &dNum, &dPayload, &dBy, &dAt)
			if qErr == nil && len(dPayload) > 0 {
				tpInquiryDraft = map[string]any{
					"po_document_id":  dPO,
					"bom_document_id": dBOM,
					"po_number":       dNum,
					"payload":         json.RawMessage(dPayload),
					"updated_by":      dBy,
					"updated_at":      dAt,
				}
			}
		}
		// Policy update: costing columns and worksheets are visible to all authenticated factory staff
		// across both Tech Pack Inquiry and Buyer PO Arrived workflows (voiding prior CEO-only restriction).
		canViewCosts := true
		if err = tx.Commit(); err != nil {
			http.Error(w, "Database unavailable", 503)
			return
		}
		actorRole := "APPROVER"
		if !isCEOOrApprover(r) {
			actorRole = "EDITOR"
		}
		reviewMode := "po"
		if rfqMode {
			reviewMode = "rfq"
		}
		docJSON(w, 200, map[string]any{
			"mode":                    reviewMode,
			"techpack_profile":        tpProfile,
			"shared_work_drafts":      sharedWorkDrafts,
			"techpack_inquiry_draft":  tpInquiryDraft,
			"po_source":               po,
			"bom_source":              bom,
			"po_options":              opts,
			"materials":               mats,
			"suppliers":               suppliers,
			"supplier_by_sku":         supplierBySKU,
			"techpack_material_hints": techHints,
			"techpack_bom_coverage":   techCoverage,
			"reconciliation_flags":    reconcileFlags,
			"pre_ob_hints":            preOBHints,
			"ob_spec_profile":         obSpecProfile,
			"drawings":                drawings,
			"existing_drafts":         existingDrafts,
			"issues":                  issues,
			"current_actor":           resolveOperatorID(r, ""),
			"actor_role":              actorRole,
			"can_view_costs":          canViewCosts,
			"status":                  "UNREVIEWED",
			"release":                 "HOLD",
		})
		return
	}
	sub, err := prepareBuyerSubmission(req, po, bom)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// Serialize concurrent saves for the same tenant + PO number so two colleagues
	// clicking Save simultaneously cannot race past the conflict detector.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, tenant+"/po/"+strings.ToUpper(strings.TrimSpace(req.PONumber))); err != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	conflictDraft, err := findConflictingBuyerDraft(ctx, tx, tenant, po.ID, req.PONumber, sub.Report.SourceSHA256)
	if err != nil {
		writeBuyerSaveFailure(w, err, "conflict check")
		return
	}
	if conflictDraft != nil && strings.TrimSpace(req.SupersedeDigest) != conflictDraft.SourceDigest {
		diffs := computeBuyerDraftDiffs(*conflictDraft, req)
		docJSON(w, http.StatusConflict, map[string]any{
			"code":          "COLLEAGUE_DRAFT_CONFLICT",
			"message":       fmt.Sprintf("Colleague %q already saved a different draft for PO %s at %s. Review the %d discrepancy(s) below and coordinate before saving.", conflictDraft.ReviewedBy, conflictDraft.PONumber, conflictDraft.CapturedAt.UTC().Format("2006-01-02 15:04 UTC"), len(diffs)),
			"colleague":     conflictDraft,
			"discrepancies": diffs,
		})
		return
	}
	rep, reused, err := persistIntakeInTx(ctx, tx, tenant, sub)
	if err != nil {
		writeBuyerSaveFailure(w, err, "order draft")
		return
	}
	for _, m := range req.Materials {
		desc := strings.TrimSpace(m.Description)
		supp := strings.TrimSpace(m.SupplierName)
		allowVal, _ := strconv.ParseFloat(strings.TrimSpace(m.AllowanceValue), 64)
		if allowVal < 0 {
			allowVal = 0
		}
		allowMode := strings.ToUpper(strings.TrimSpace(m.AllowanceMode))
		if allowMode != "FIXED" {
			allowMode = "PCT"
		}
		intake.UpdateOrderIntakeBOMMeta(ctx, tx, tenant, rep.ID, strings.TrimSpace(m.ColorCode), strings.TrimSpace(m.SKU), desc, supp, allowVal, allowMode)
	}
	mapping, err := json.Marshal(req)
	if err != nil {
		http.Error(w, "Invalid mapping", 400)
		return
	}
	reviewedBy := resolveOperatorID(r, "")
	handoffID, err := intake.UpsertBuyerOrderHandoff(ctx, tx, tenant, rep.ID, po.ID, bom.ID, sub.Report.SourceSHA256, reviewedBy, strings.TrimSpace(req.ReviewNote), mapping)
	if err != nil {
		writeBuyerSaveFailure(w, err, "document handoff")
		return
	}
	if err = tx.Commit(); err != nil {
		writeBuyerSaveFailure(w, err, "transaction commit")
		return
	}
	rep.Origin = "REVIEWED_DOCUMENT_MAPPING"
	docJSON(w, map[bool]int{true: 200, false: 201}[reused], map[string]any{"intake": rep, "handoff_id": handoffID, "reused": reused, "status": "PROPOSED", "release": "HOLD", "next": "/material-planning", "source_note": "The existing order and BOM quantities are proposals. Original sources remain in Document Intelligence."})
}

func buyerSaveError(err error) (int, string, string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "42P01", "42703":
			return http.StatusServiceUnavailable, "Order database setup is incomplete. Ask an administrator to check migrations 0007 and 0014. No draft was saved.", pgErr.Code
		case "42501":
			return http.StatusServiceUnavailable, "The application cannot write to the order database. Ask an administrator to check the database role permissions. No draft was saved.", pgErr.Code
		case "23505":
			return http.StatusConflict, "This order conflicts with an existing saved record. Ask an administrator to inspect the conflicting entry. No new draft was saved.", pgErr.Code
		case "23503":
			switch pgErr.ConstraintName {
			case "order_intakes_v5_tenant_id_fkey", "buyer_order_handoffs_v65c1_tenant_id_fkey":
				return http.StatusServiceUnavailable, "Factory account setup is incomplete. Ask an administrator to verify the configured factory identity. No draft was saved.", pgErr.Code
			case "buyer_order_handoffs_v65c1_tenant_id_po_document_id_fkey", "buyer_order_handoffs_v65c1_tenant_id_bom_document_id_fkey":
				return http.StatusConflict, "A selected source document is not linked to this factory. Refresh the file list. No draft was saved.", pgErr.Code
			default:
				return http.StatusServiceUnavailable, "A required database link could not be verified. Ask an administrator to check the server log. No draft was saved.", pgErr.Code
			}
		case "23514", "22001", "22003", "22P02":
			return http.StatusConflict, "An order value does not fit the stored-data rules. Check the draft fields and try again. No draft was saved.", pgErr.Code
		case "57014":
			return http.StatusServiceUnavailable, "Saving timed out. Please try again. No draft was saved.", pgErr.Code
		}
		return http.StatusServiceUnavailable, "The order database rejected this draft. Ask an administrator to check the server log. No draft was saved.", pgErr.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusServiceUnavailable, "Saving timed out. Please try again. No draft was saved.", "deadline"
	}
	return http.StatusServiceUnavailable, "The order database could not save this draft. Ask an administrator to check the server log. No draft was saved.", "unknown"
}

func writeBuyerSaveFailure(w http.ResponseWriter, err error, stage string) {
	status, message, code := buyerSaveError(err)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		log.Printf("buyer-review: failed at %s (sqlstate=%s table=%s constraint=%s)", stage, code, pgErr.TableName, pgErr.ConstraintName)
	} else {
		log.Printf("buyer-review: failed at %s (class=%s type=%T)", stage, code, err)
	}
	http.Error(w, message, status)
}

var (
	peiColorHeaderRe = regexp.MustCompile(`(?im)\b([A-Z]{2,6}[0-9]{3,10})\s+([0-9]{2,4})\s+[A-Z0-9]{1,4}\b[^\n]*?N/A,\s*([A-Z][A-Z0-9 ]{1,24}?)\s+([0-9]{4}\.[0-9]{2}\.[0-9]{4})\s+([0-9]+\.[0-9]{2})\s+[0-9]+\.[0-9]{2}\s+([0-9]+\.[0-9]{2})\s+([0-9,]+\.[0-9]{2})`)
	peiSKURowRe      = regexp.MustCompile(`(?m)\b([A-Z]{2,6}[0-9]{3,10})\s+([0-9]{2,4})\s+[A-Z0-9]{1,4}\s+([0-9]{2})\s+([0-9]{2})\s+([0-9]+)\s+([0-9,]+)\s+([0-9,]+)\b`)
)

func detectPrepackSummaryPDFOrder(segments []buyerEvidence) (*buyerOrderOption, string) {
	var full strings.Builder
	firstOrd := 0
	for _, seg := range segments {
		if seg.Kind != "PAGE" {
			continue
		}
		if firstOrd == 0 {
			firstOrd = seg.Ordinal
		}
		full.WriteString(seg.Content)
		full.WriteByte('\n')
	}
	text := full.String()
	upper := strings.ToUpper(text)
	if !strings.Contains(upper, "PURCHASE ORDER") || !strings.Contains(upper, "PO NUMBER:") {
		return nil, ""
	}
	rawPO := extractFirstMatch(text, `(?im)PO\s+Number:\s*([A-Za-z0-9 _-]{2,32})`)
	if rawPO == "" {
		return nil, ""
	}
	poNum := strings.Join(strings.Fields(rawPO), "-")
	styleCode := extractFirstMatch(text,
		`(?im)^\s*([A-Z]{2,6}[0-9]{3,10})\.[0-9]{2,4}\.`,
		`(?im)^\s*([A-Z]{2,6}[0-9]{3,10})\s+[0-9]{3}\s+BC\b`,
		`(?im)(?:STYLE|PROJECT)\s*(?:#|NO\.?|CODE)?\s*:\s*([A-Za-z0-9_-]{3,32})`,
	)
	if styleCode == "" {
		styleCode = "STYLE-TBD"
	}

	// Parse per-page color names, HTS, MSRP, unit price, and all Prepack Content SKU rows
	colorNames := map[string]string{}
	htsCode, msrp, unitCost := "", "", ""
	skus := []buyerSKU{}
	seenSKU := map[string]bool{}

	for _, seg := range segments {
		if seg.Kind != "PAGE" {
			continue
		}
		for _, m := range peiColorHeaderRe.FindAllStringSubmatch(seg.Content, -1) {
			colCode := strings.TrimSpace(m[2])
			colName := strings.ReplaceAll(strings.TrimSpace(m[3]), " ", "_")
			colorNames[colCode] = colCode + "_" + colName
			if htsCode == "" {
				htsCode = strings.TrimSpace(m[4])
			}
			if msrp == "" {
				msrp = "$" + strings.TrimSpace(m[5])
			}
			if unitCost == "" {
				unitCost = "$" + strings.TrimSpace(m[6])
			}
		}
		for _, m := range peiSKURowRe.FindAllStringSubmatch(seg.Content, -1) {
			st, colCode, waist, inseam := m[1], m[2], m[3], m[4]
			a, b := strings.ReplaceAll(m[6], ",", ""), strings.ReplaceAll(m[7], ",", "")
			upc, qtyStr := a, b
			if len(b) >= 10 && len(a) < 10 {
				upc, qtyStr = b, a
			}
			qty, err := strconv.ParseInt(qtyStr, 10, 64)
			if err != nil || qty <= 0 {
				continue
			}
			colorLabel := colorNames[colCode]
			if colorLabel == "" {
				colorLabel = "COLOR_" + colCode
			}
			sizeLabel := waist + "/" + inseam
			dedup := colorLabel + "\x00" + sizeLabel
			if seenSKU[dedup] {
				continue
			}
			seenSKU[dedup] = true
			blisterRatio, _ := strconv.Atoi(strings.TrimSpace(m[5]))
			packRatio := ""
			pcsPerCtnStr := extractFirstMatch(text, `(?im)\b([0-9]{1,3})\s+PCS\s+PER\s+(?:MASTER\s+)?CARTON\b`)
			pcsPerBlisterStr := extractFirstMatch(text, `(?im)\b[0-9]{1,2}\s*/\s*([0-9]{1,3})\s+PCS\s+PER\s+BLISTER\s+PACK\b`)
			if pcsPerCtnStr != "" && pcsPerBlisterStr != "" {
				packRatio = pcsPerCtnStr + "/" + pcsPerBlisterStr
			} else if pcsPerCtnStr != "" {
				packRatio = pcsPerCtnStr
			} else {
				packRatio = extractFirstMatch(text,
					`(?im)(?:PACK\s*RATIO|PREPACK|CARTON\s*PACK)\s*[:#]?\s*([0-9]{1,3}(?:\s*/\s*[0-9]{1,3})?)`,
					`(?im)\b([0-9]{1,3})\s*(?:PCS|UNITS)\s*/\s*(?:CTN|CARTON|CASE)\b`,
				)
			}
			skus = append(skus, buyerSKU{
				Color:          colorLabel,
				Size:           sizeLabel,
				Quantity:       qty,
				UPC:            upc,
				MaterialNumber: st + "-" + colCode,
				BuyerStyleNo:   st,
				PackRatio:      strings.ReplaceAll(packRatio, " ", ""),
				BlisterRatio:   blisterRatio,
				UnitCost:       unitCost,
				SourceOrdinal:  seg.Ordinal,
			})
		}
	}

	qtyStr := extractFirstMatch(text, `(?im)Total\s+Qty:\s*[\r\n\s]*([0-9,]{1,12})`)
	totalQty, _ := strconv.ParseInt(strings.ReplaceAll(qtyStr, ",", ""), 10, 64)
	totalAmt := extractFirstMatch(text, `(?im)Total\s+Amount:\s*([0-9,]+\.[0-9]{2})`)
	if totalAmt != "" {
		totalAmt = "$" + totalAmt
	}
	totalCases := extractFirstMatch(text, `(?im)(?:TOTAL\s+(?:CASES|CARTONS|CTNS))\s*[:#]?\s*([0-9,]{1,9})`)
	if totalCases == "" && totalQty > 0 && len(skus) > 0 && skus[0].PackRatio != "" {
		pcsStr := strings.Split(skus[0].PackRatio, "/")[0]
		if pcsPerCtn, err := strconv.ParseInt(pcsStr, 10, 64); err == nil && pcsPerCtn > 0 && totalQty%pcsPerCtn == 0 {
			totalCases = strconv.FormatInt(totalQty/pcsPerCtn, 10)
		}
	}

	d := &buyerOrderDetails{
		SalesOrderNo:    extractFirstMatch(text, `(?im)WS#:\s*([A-Za-z0-9._-]+)`, `(?im)PO\s+Confirmation#[^\n]*[\r\n]+[^\n]*\b([0-9]{5,}\.[A-Z]{2})\b`),
		CustomerPONo:    poNum,
		ProjectNo:       styleCode,
		BuyerStyleNo:    styleCode,
		ItemDesc:        extractFirstMatch(text, `(?im)ITEM\s+DESC(?:RIPTION)?\s*:[ \t]*([^\n]+)`, `(?im)STYLE\s+DESC(?:RIPTION)?\s*:[ \t]*([^\n]+)`, `(?im)Description\s*:[ \t]*([^\n]+)`),
		MaterialNo:      extractFirstMatch(text, `(?im)FABRIC\s+REFERENCE\s+NO\s*:[ \t]*([A-Za-z0-9_-]+)`),
		SupplierNo:      extractFirstMatch(text, `(?im)Supplier\s*:[ \t]*([A-Za-z0-9_-]+)`),
		Customer:        extractFirstMatch(text, `(?im)(?:CUSTOMER|BUYER|BILL\s+TO|SOLD\s+TO)\s*:[ \t]*([A-Z0-9][A-Z0-9 .,'&-]{2,60})`, `(?im)^\s*([A-Z][A-Z0-9 .,'&-]{2,45}(?:LLC|INC\.?|LTD\.?|CORP\.?))(?:\s{2,}|$)`),
		Buyer:           extractFirstMatch(text, `(?im)ATTN\s*:[ \t]*([A-Z][A-Z .'-]{2,40})`),
		VendorCode:      extractFirstMatch(text, `(?im)Supplier\s+Name\s*:[ \t]*([A-Z][A-Z0-9 .,'&-]{2,60})`),
		GoodsSupplier:   extractFirstMatch(text, `(?im)(?:GOODS\s+SUPPLIER|MANUFACTURER|FACTORY\s+NAME)\s*[:#][ \t]*([^\n]+)`, `(?im)Factory\s*:[ \t]*[A-Za-z0-9_-]+\s*\n\s*([A-Z][A-Z0-9 .,'&-]{3,60})`, `(?im)Supplier\s+Name\s*:[ \t]*([A-Z][A-Z0-9 .,'&-]{2,60})`),
		CountryOfOrigin: extractFirstMatch(text, `(?im)(?:COUNTRY\s+OF\s+ORIGIN|ORIGIN\s+COUNTRY|MADE\s+IN|COO)\s*[:#]?[ \t]*([A-Za-z][A-Za-z .'-]{1,40})`),
		FactoryID:       extractFirstMatch(text, `(?im)Factory\s*:[ \t]*([A-Za-z0-9_-]+)`),
		Season:          extractFirstMatch(text, `(?im)\b(SP20[0-9]{2}|FA20[0-9]{2}|SU20[0-9]{2}|HO20[0-9]{2})\b`),
		UnitCost:        unitCost,
		RetailPrice:     msrp,
		TotalOrderValue: totalAmt,
		TotalCases:      totalCases,
		Warehouse:       extractFirstMatch(text, `(?im)Warehouse\s*\([^)]*\)\s*:[ \t]*([^\n]+)`),
		ExFactoryDate:   extractFirstMatch(text, `(?im)DELIVERY\s+DATE\s*:[ \t]*([0-9/-]+)`, `(?im)\b([0-9]{2}-[A-Za-z]{3}-20[0-9]{2})\b`),
		Incoterms:       extractFirstMatch(text, `(?im)Inco\s*Terms\s*:[ \t]*([^\n]+)`),
		ShipMode:        extractFirstMatch(text, `(?im)Ship\s+Via[^\n]*[\r\n]+[^\n]*\b(SEA|AIR|OCEAN)\b`),
		PortOfExit:      extractFirstMatch(text, `(?im)FOB\s+Point[ \t]+([A-Z0-9_-]+)`),
		FabricSpec:      extractFirstMatch(text, `(?im)FABRIC\s+DETAILS\s*:[ \t]*([^\n/]+)`),
		FabricContent:   extractFirstMatch(text, `(?im)FABRIC\s+CONTENT\s*:[ \t]*([^/\n]+)`),
		FabricWeightGSM: extractFirstMatch(text, `(?im)FABRIC\s+WEIGHT\s*:[ \t]*([0-9]+\s*GSM)`),
		HTSCode:         htsCode,
		Accessories: map[string]string{
			"LABEL":   extractFirstMatch(text, `(?im)Label\s+Name\s*:[ \t]*([A-Za-z0-9 _-]+)`),
			"BODY_NO": extractFirstMatch(text, `(?im)BODY\s+NUMBER\s*:[ \t]*([A-Za-z0-9_-]+)`),
			"WASH":    extractFirstMatch(text, `(?im)WASH\s*:[ \t]*([^/\n]+)`),
		},
		PackingRules: []string{},
	}
	if pcsPerCtn, err := strconv.Atoi(extractFirstMatch(text, `(?im)\b([0-9]{1,3})\s+PCS\s+PER\s+(?:MASTER\s+)?CARTON\b`)); err == nil && pcsPerCtn > 0 {
		d.PcsPerCarton = pcsPerCtn
	}
	if pcsPerBlister, err := strconv.Atoi(extractFirstMatch(text, `(?im)\b[0-9]{1,2}\s*/\s*([0-9]{1,3})\s+PCS\s+PER\s+BLISTER\s+PACK\b`)); err == nil && pcsPerBlister > 0 {
		d.PcsPerBlister = pcsPerBlister
	}
	hasMultiSKURatio := false
	if len(skus) > 1 {
		for _, sk := range skus {
			if sk.BlisterRatio > 0 {
				hasMultiSKURatio = true
				break
			}
		}
	}
	if hasMultiSKURatio || strings.Contains(upper, "PREPACK") || strings.Contains(upper, "BLISTER PACK") {
		d.PackingMode = "ASSORTED_PREPACK"
		d.BlisterMode = "ASSORTED_PREPACK"
	}
	for _, seg := range segments {
		if seg.Ordinal != firstOrd {
			continue
		}
		for _, line := range strings.Split(seg.Content, "\n") {
			tr := strings.TrimSpace(line)
			u := strings.ToUpper(tr)
			if strings.HasPrefix(u, "PACK TYPE:") || strings.Contains(u, "PCS PER MASTER CARTON") ||
				strings.Contains(u, "PCS PER BLISTER PACK") || strings.Contains(u, "NO BROKEN PREPACKS") ||
				strings.Contains(u, "NO SHORTAGES ALLOW") {
				d.PackingRules = append(d.PackingRules, strings.Join(strings.Fields(tr), " "))
			}
		}
	}

	if len(skus) == 0 {
		if totalQty <= 0 {
			return nil, ""
		}
		skus = []buyerSKU{{Color: "ASSORTED", Size: "PREPACK", Quantity: totalQty, SourceOrdinal: firstOrd}}
		warn := fmt.Sprintf("PO %s (%s) cover sheet lists Total Qty %d without a bulk size breakdown; replace ASSORTED/PREPACK before staging", poNum, styleCode, totalQty)
		return &buyerOrderOption{PONumber: poNum, StyleCode: styleCode, Details: d, SKUs: skus}, warn
	}

	var sumExtracted int64
	for _, sk := range skus {
		sumExtracted += sk.Quantity
	}
	warn := fmt.Sprintf("Structured Prepack PO %s (%s): extracted %d colorway/size SKU lines (%d pcs); verify quantities and buyer revisions before staging", poNum, styleCode, len(skus), sumExtracted)
	if totalQty > 0 && sumExtracted != totalQty {
		warn = fmt.Sprintf("QUANTITY MISMATCH on PO %s (%s): extracted %d pcs across %d SKU lines vs printed Total Qty %d pcs — inspect source pages before staging", poNum, styleCode, sumExtracted, len(skus), totalQty)
	}
	return &buyerOrderOption{PONumber: poNum, StyleCode: styleCode, Details: d, SKUs: skus}, warn
}

func (s *EdgeServer) handleBuyerWorkDraft(w http.ResponseWriter, r *http.Request) {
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

	if r.Method == http.MethodGet {
		poDoc := strings.TrimSpace(r.URL.Query().Get("po_document_id"))
		bomDoc := strings.TrimSpace(r.URL.Query().Get("bom_document_id"))
		poNum := strings.TrimSpace(r.URL.Query().Get("po_number"))
		styleQ := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style")))
		if styleQ != "" && (!validDocSourceID(poDoc) || !validDocSourceID(bomDoc) || poNum == "") {
			// Cross-screen / multi-user lookup by Style (e.g., Costing loading Option 1 Tech Pack BOM guesstimates)
			var d struct {
				PODocumentID  string          `json:"po_document_id"`
				BOMDocumentID string          `json:"bom_document_id"`
				PONumber      string          `json:"po_number"`
				Payload       json.RawMessage `json:"payload"`
				UpdatedBy     string          `json:"updated_by"`
				UpdatedAt     time.Time       `json:"updated_at"`
			}
			var rawPayload []byte
			qErr := tx.QueryRowContext(ctx, `
				SELECT po_document_id, bom_document_id, po_number, payload, updated_by, updated_at
				FROM buyer_work_drafts_v56
				WHERE tenant_id=$1
				  AND (UPPER(COALESCE(payload->>'style_code',''))=$2 OR UPPER(po_number)='INQ-' || $2)
				ORDER BY updated_at DESC
				LIMIT 1`, tenant, styleQ).Scan(&d.PODocumentID, &d.BOMDocumentID, &d.PONumber, &rawPayload, &d.UpdatedBy, &d.UpdatedAt)
			_ = tx.Commit()
			if errors.Is(qErr, sql.ErrNoRows) {
				docJSON(w, http.StatusOK, map[string]any{"draft": nil})
				return
			}
			if qErr != nil {
				http.Error(w, "Failed to load shared work draft", http.StatusServiceUnavailable)
				return
			}
			d.Payload = json.RawMessage(rawPayload)
			docJSON(w, http.StatusOK, map[string]any{"draft": d})
			return
		}
		if !validDocSourceID(poDoc) || !validDocSourceID(bomDoc) || poNum == "" {
			docJSON(w, http.StatusBadRequest, map[string]string{"error": "po_document_id, bom_document_id, and po_number (or style) required"})
			return
		}
		d, err := intake.LoadSharedWorkDraft(ctx, tx, tenant, poDoc, bomDoc, poNum)
		if err != nil {
			http.Error(w, "Failed to load shared work draft", http.StatusServiceUnavailable)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"draft": d})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, PUT, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PODocumentID  string          `json:"po_document_id"`
		BOMDocumentID string          `json:"bom_document_id"`
		PONumber      string          `json:"po_number"`
		Payload       json.RawMessage `json:"payload"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
		return
	}
	if !validDocSourceID(req.PODocumentID) || !validDocSourceID(req.BOMDocumentID) || strings.TrimSpace(req.PONumber) == "" {
		docJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid shared draft key"})
		return
	}
	actor := resolveOperatorID(r, "")
	if err = intake.UpsertSharedWorkDraft(ctx, tx, tenant, req.PODocumentID, req.BOMDocumentID, strings.TrimSpace(req.PONumber), req.Payload, actor); err != nil {
		http.Error(w, "Failed to save shared work draft", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"saved": true, "updated_by": actor})
}

func joinSegmentText(segments []buyerEvidence) string {
	var b strings.Builder
	for _, seg := range segments {
		b.WriteString(seg.Content)
		b.WriteByte('\n')
	}
	return b.String()
}

func buildBuyerReconciliationFlags(opts []buyerOrderOption, techHints []buyerBOMHint, po, bom buyerSource) []buyerReconciliationFlag {
	flags := []buyerReconciliationFlag{}
	poText := strings.ToUpper(joinSegmentText(po.Segments))
	bomText := strings.ToUpper(joinSegmentText(bom.Segments))
	// True ONLY when an actual Buyer PO document is being reconciled against a Tech Pack.
	// In Stage 1 (Tech Pack Inquiry — no PO yet), po and bom are the same document, so PO-vs-TechPack
	// override/mismatch alerts must NEVER fire as false positives.
	hasSeparatePO := (po.ID != "" && bom.ID != "" && po.ID != bom.ID) ||
		(po.ID == "" && bom.ID == "" && strings.TrimSpace(poText) != "" && poText != bomText)

	seen := map[string]bool{}
	add := func(code, sev, cat, title, detail string) {
		if seen[code] {
			return
		}
		seen[code] = true
		flags = append(flags, buyerReconciliationFlag{Code: code, Severity: sev, Category: cat, Title: title, Detail: detail})
	}

	// --- A. PO vs. Tech Pack Reconciliation Alerts (ONLY when a formal PO is loaded) ---
	if hasSeparatePO {
		if strings.Contains(poText, "NO HANGER") || strings.Contains(poText, "FOLDED TABLE PROGRAM") {
			hangerCount := 0
			for _, h := range techHints {
				u := strings.ToUpper(h.Component + " " + h.MaterialLabel)
				if strings.Contains(u, "HANGER") || strings.Contains(u, "SIZER CLIP") || strings.Contains(u, "SIZER_") {
					hangerCount++
				}
			}
			if hangerCount > 0 || strings.Contains(bomText, "PINCH GRIP HANGER") || strings.Contains(bomText, "HANGER SIZER") {
				add("PO_OVERRIDE_NO_HANGER", "WARN", "PACKAGING",
					"PO overrides Tech Pack: Folded Table Program (No Hanger)",
					fmt.Sprintf("PO specifies NO HANGER / Folded packing; exclude %d Tech Pack hanger/sizer clip item(s) from BOM & costing.", hangerCount))
			}
		}
		if strings.Contains(poText, "NO BROKEN PREPACKS") || strings.Contains(poText, "NO SHORTAGES ALLOW") {
			add("ZERO_BROKEN_PREPACK_POLICY", "INFO", "PACKAGING",
				"Zero broken prepacks / strict assortment compliance",
				"Buyer prohibits irregular cartons or broken prepacks; carton math must reconcile to zero remainder before quote lock.")
		}
		if strings.Contains(poText, "SHADE BAND") && strings.Contains(poText, "BEFORE MILL RELEASES") {
			add("MILL_SHADE_BAND_GATE", "BLOCKER", "COMPLIANCE",
				"Mill shade-band approval required before fabric release",
				"Submit production lot shade bands to buyer Design/Merchandising before mill dispatches bulk fabric to factory.")
		}
		if len(opts) > 0 && len(techHints) > 0 {
			bomFlat := strings.Join(strings.Fields(bomText), " ")
			missing := []string{}
			for _, sk := range opts[0].SKUs {
				cNorm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(sk.Color), "_", " "))
				if cNorm == "" || cNorm == "ASSORTED" {
					continue
				}
				parts := strings.Fields(cNorm)
				probe := cNorm
				if len(parts) >= 2 && len(parts[0]) >= 2 && len(parts[0]) <= 4 {
					allDigits := true
					for _, ch := range parts[0] {
						if ch < '0' || ch > '9' {
							allDigits = false
							break
						}
					}
					if allDigits {
						probe = strings.Join(parts[1:], " ")
					}
				}
				if probe != "" && !strings.Contains(bomFlat, probe) {
					found := false
					for _, m := range missing {
						if m == probe {
							found = true
							break
						}
					}
					if !found {
						missing = append(missing, probe)
					}
				}
			}
			if len(missing) > 0 {
				add("COLORWAY_NOT_IN_TECHPACK", "WARN", "BOM",
					"PO colorway(s) not listed in Tech Pack BOM",
					fmt.Sprintf("PO orders %s; confirm lab-dip, DTM button/zipper/thread shade codes with buyer before costing.", strings.Join(missing, ", ")))
			}
		}
	}

	// --- B. Genuine Tech Pack Spec Traps & Compliance Rules (Zero Noise / Zero False Positives) ---
	// At the Tech Pack inquiry stage, factory managers intentionally use conservative domain estimates
	// for fabric width, SPI, consumption, and projected quantities (ambiguity protects margin).
	// Surface ONLY real hazards/traps inside the Tech Pack that would cause costly errors if overlooked.
	if strings.Contains(bomText, "_DNU") || strings.Contains(bomText, "DNU [") {
		add("SPEC_DNU_PRESENT", "WARN", "SPEC",
			"Tech Pack contains superseded (DNU) measurement table",
			"Ignore any *_DNU graded spec page and verify measurements against the latest active spec table before cutting or sampling.")
	}
	if strings.Contains(bomText, "DEVELOPMENT SPEC") {
		sev := "WARN"
		if hasSeparatePO {
			sev = "BLOCKER"
		}
		add("SPEC_DEVELOPMENT_ONLY", sev, "SPEC",
			"Tech Pack is Development Spec (In Work)",
			"Confirm final approved Production Spec & Fit Sample sign-off with buyer before bulk fabric order or cutting.")
	} else if strings.Contains(bomText, "MEASUREMENT SET HAS NO FIT SAMPLES") {
		add("SPEC_NO_FIT_SAMPLES", "WARN", "SPEC",
			"Tech Pack measurement set has no fit samples attached",
			"Confirm latest approved Fit / PP sample sign-off with buyer before releasing bulk cutting.")
	}
	if cutNote := extractFirstMatch(joinSegmentText(bom.Segments), `(?im)([^\n]*USE\s+AFTER\s+PO#[^\n]+)`); cutNote != "" {
		add("PO_CUTOFF_TRIM_SWITCH", "WARN", "BOM",
			"PO-number cutoff rule in Production Notes",
			strings.Join(strings.Fields(cutNote), " "))
	}
	if rn := extractFirstMatch(bomText, `(?i)MUST\s+USE\s+RN\s*#?\s*([0-9]{4,8})`); rn != "" {
		add("MANDATORY_PRIVATE_BRAND_RN", "INFO", "COMPLIANCE",
			fmt.Sprintf("Mandatory buyer RN %s labeling", rn),
			fmt.Sprintf("All private-brand care/content artwork must carry buyer RN %s (supplier RN prohibited).", rn))
	}
	if strings.Contains(bomText, "ASTM F-963") {
		add("ZIPPER_TORQUE_TEST", "INFO", "COMPLIANCE",
			"ASTM F-963 zipper torque test required (4 lbs / 10s)",
			"Include lab testing cost & turnaround buffer in Costing Other Costs and Sampling TNA.")
	}
	if strings.Contains(bomText, "CONTINUE WITH THAT SAME LAB") || strings.Contains(bomText, "MUST OCCUR IN THE SAME FACILITY") {
		add("SINGLE_LAB_12M_LOCK", "INFO", "COMPLIANCE",
			"Single 3rd-party test lab lock-in",
			"Once a nominated lab is selected for initial/PP testing, all subsequent production and retest samples must stay at the same facility.")
	}
	if strings.Contains(bomText, "9 LOOPS") || strings.Contains(bomText, "9-LOOPS") {
		add("SIZE_DEPENDENT_BELT_LOOPS", "INFO", "SPEC",
			"Size-dependent belt loop count (7 loops regular vs 9 loops extended)",
			"Verify max waist size; extended sizes require 9 belt loops and larger pocket bags in OB SAM.")
	}

	return flags
}

// buildBuyerPreOBHints keeps backward compatibility for callers with only bom source.
func buildBuyerPreOBHints(ctx context.Context, tx *sql.Tx, tenant string, bom buyerSource) []buyerPreOBHint {
	hints, _ := buildBuyerPreOBHintsWithProfile(ctx, tx, tenant, nil, nil, buyerSource{}, bom)
	return hints
}

// buildBuyerPreOBHintsWithProfile runs the generic 3-Layer Master Operation Library &
// Slot-Based Tech Pack -> OB Synthesis Engine (v61):
//  1. Extracts a style-agnostic GarmentSpecProfile (family, fabric factor, mutually-exclusive slots, BOM counts, size rules, CTQ).
//  2. Loads the tenant-owned Master Operation Library (ob_master_operations_v61).
//  3. Deterministically synthesizes zero-duplicate, stage-ordered ops with auto-RFID & CTQ checkpoints.
//  4. Preserves legacy Ch 01 custom RATE ops ONLY when garment family is GENERIC (unknown),
//     preventing generic/denim rate-master rows from colliding with classified garments.
func buildBuyerPreOBHintsWithProfile(
	ctx context.Context,
	tx *sql.Tx,
	tenant string,
	opts []buyerOrderOption,
	techHints []buyerBOMHint,
	po, bom buyerSource,
) ([]buyerPreOBHint, garmentSpecProfile) {
	profile := extractGarmentSpecProfile(opts, techHints, po, bom)
	catalog := loadTenantMasterOperations(ctx, tx, tenant)
	hints := synthesizeOBFromSpecProfile(catalog, &profile)

	// For unclassified generic styles without a specific garment family match, also include
	// published Ch 01 OB Rate Master entries that don't duplicate existing codes.
	if profile.GarmentFamily == "GENERIC" && tx != nil {
		seenOp := map[string]bool{}
		for _, h := range hints {
			seenOp[h.OperationCode] = true
		}
		if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_pre_ob_refs`); spErr == nil {
			rows, err := tx.QueryContext(ctx, `
				SELECT DISTINCT ON (entity_key) entity_key, attributes
				FROM factory_reference_versions_v65b4
				WHERE tenant_id=$1 AND entity_type='RATE' AND action='PUBLISH'
				ORDER BY entity_key, revision DESC LIMIT 40`, tenant)
			if err == nil {
				for rows.Next() {
					var key string
					var raw []byte
					if rows.Scan(&key, &raw) == nil {
						var attrs map[string]string
						if json.Unmarshal(raw, &attrs) == nil {
							sam := extractFirstMatch(attrs["unit_note"], `(?i)SAM\s+([0-9]+(?:\.[0-9]+)?)`)
							code := strings.SplitN(key, " ", 2)[0]
							if sam != "" && !seenOp[code] {
								seenOp[code] = true
								hints = append(hints, buyerPreOBHint{
									Section:       "Assembly",
									OperationCode: code,
									OperationName: attrs["cost_type"],
									MachineClass:  "SINGLE_NEEDLE_LOCKSTITCH",
									MachineType:   "SNLS",
									Frequency:     1,
									SkillGrade:    "B",
									DefaultSAM:    sam,
									TrackSinglePc: true,
									SourceNote:    "Published Ch 01 OB Rate Master",
								})
							}
						}
					}
				}
				rows.Close()
			} else {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_pre_ob_refs`)
			}
			_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_pre_ob_refs`)
		}
	}

	return hints, profile
}

var redactPriceTokenRe = regexp.MustCompile(`(?i)(?:[\$€£]\s*[0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?(?:\s*/\s*[A-Za-z]+)?)`)

func isCEOOrApprover(r *http.Request) bool {
	editor := strings.TrimSpace(os.Getenv("AGIPAREL_EDITOR_USER"))
	if editor == "" {
		return true
	}
	return !strings.EqualFold(resolveOperatorID(r, ""), editor)
}

// Costing is now open to all authenticated factory staff (CEO-only costing restriction voided).
func requireCEOOrApprover(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r)
	}
}

func handleCostingRedirect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	target := "/static/costing.html"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func redactPriceText(s string) string {
	if s == "" {
		return s
	}
	return strings.TrimSpace(redactPriceTokenRe.ReplaceAllString(s, "[CEO-ONLY]"))
}

func redactBuyerSourceCosts(src *buyerSource) {
	if src == nil {
		return
	}
	for i := range src.Segments {
		src.Segments[i].Content = redactPriceText(src.Segments[i].Content)
	}
}

func redactBuyerReviewCosts(opts []buyerOrderOption, techHints []buyerBOMHint, drafts []buyerSavedDraft) {
	for i := range opts {
		if opts[i].Details != nil {
			opts[i].Details.UnitCost = ""
			opts[i].Details.RetailPrice = ""
			opts[i].Details.TotalOrderValue = ""
		}
		for j := range opts[i].SKUs {
			opts[i].SKUs[j].UnitCost = ""
			opts[i].SKUs[j].LineTotal = ""
		}
		for j := range opts[i].POMaterials {
			opts[i].POMaterials[j].Component = redactPriceText(opts[i].POMaterials[j].Component)
			opts[i].POMaterials[j].MaterialLabel = redactPriceText(opts[i].POMaterials[j].MaterialLabel)
		}
	}
	for i := range techHints {
		techHints[i].Component = redactPriceText(techHints[i].Component)
		techHints[i].MaterialLabel = redactPriceText(techHints[i].MaterialLabel)
	}
	for i := range drafts {
		for j := range drafts[i].SKUs {
			drafts[i].SKUs[j].UnitCost = ""
			drafts[i].SKUs[j].LineTotal = ""
		}
	}
}
