// Author: Sunil Jain, 2026-10-28 — Accept workbook evidence without weakening buyer-order validation.
// Agiparel Batch 05 — deterministic, source-backed PO/BOM intake.
// A staged submission is a proposed document, NOT an approved production order.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/intake"
)

const intakeMaxFile = 2 << 20
const intakeMaxRows = 2000

var intakeCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./-]*$`)

type intakeSKU = intake.OrderSKU
type intakeMaterial = intake.OrderMaterial
type intakeReport = intake.OrderReport

type sourceSubmission struct {
	Report  intakeReport
	PO, BOM []byte
}

func checkCode(label, value string, max int) error {
	if value == "" || len(value) > max || !intakeCode.MatchString(value) {
		return fmt.Errorf("%s: use 1–%d alphanumeric/_./- characters", label, max)
	}
	return nil
}
func parseCSV(raw []byte, header []string) ([][]string, error) {
	if len(raw) == 0 || len(raw) > intakeMaxFile || bytes.IndexByte(raw, 0) >= 0 {
		return nil, errors.New("CSV must be nonempty UTF-8 text under 2 MiB")
	}
	if !utf8Valid(raw) {
		return nil, errors.New("CSV contains invalid UTF-8")
	}
	rd := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})))
	rd.FieldsPerRecord = len(header)
	rd.TrimLeadingSpace = true
	rd.ReuseRecord = false
	h, err := rd.Read()
	if err != nil {
		return nil, fmt.Errorf("CSV header: %w", err)
	}
	for i, v := range header {
		if strings.TrimSpace(h[i]) != v {
			return nil, fmt.Errorf("CSV header column %d must be %q", i+1, v)
		}
	}
	rows := make([][]string, 0)
	for {
		r, e := rd.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, fmt.Errorf("CSV row %d: %w", len(rows)+2, e)
		}
		if len(rows) >= intakeMaxRows {
			return nil, errors.New("CSV exceeds 2000 data rows")
		}
		for i := range r {
			r[i] = strings.TrimSpace(r[i])
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return nil, errors.New("CSV has no data rows")
	}
	return rows, nil
}
func utf8Valid(b []byte) bool { return utf8.Valid(b) }

func parseIntake(poRaw, bomRaw []byte, poName, bomName string) (sourceSubmission, error) {
	poRows, err := parseCSV(poRaw, []string{"po_number", "style_code", "color_code", "size_code", "ordered_qty", "upc"})
	if err != nil {
		return sourceSubmission{}, fmt.Errorf("buyer PO: %w", err)
	}
	bomRows, err := parseCSV(bomRaw, []string{"style_code", "material_sku", "category", "qty_per_garment", "uom"})
	if err != nil {
		return sourceSubmission{}, fmt.Errorf("BOM: %w", err)
	}
	r := intakeReport{Status: "PROPOSED", Readiness: "HOLD", Origin: "SOURCE_CSV", POFile: poName, BOMFile: bomName, SKUs: []intakeSKU{}, Materials: []intakeMaterial{}, Holds: []string{"Buyer/source identity and revisions require authorized review", "Tech pack, approved sample, OB, label/pack and shipping obligations require verification", "Material eligibility, inspected stock, capacity and production release are not authorized"}}
	seenSku := map[string]bool{}
	for i, row := range poRows {
		if err = checkCode("PO number", row[0], 64); err != nil {
			return sourceSubmission{}, fmt.Errorf("PO row %d: %w", i+2, err)
		}
		if err = checkCode("style code", row[1], 64); err != nil {
			return sourceSubmission{}, fmt.Errorf("PO row %d: %w", i+2, err)
		}
		if err = checkCode("color", row[2], 64); err != nil {
			return sourceSubmission{}, fmt.Errorf("PO row %d: %w", i+2, err)
		}
		if err = checkCode("size", row[3], 32); err != nil {
			return sourceSubmission{}, fmt.Errorf("PO row %d: %w", i+2, err)
		}
		if row[5] != "" {
			if err = checkCode("UPC", row[5], 64); err != nil {
				return sourceSubmission{}, fmt.Errorf("PO row %d: %w", i+2, err)
			}
		}
		q, e := strconv.ParseInt(row[4], 10, 64)
		if e != nil || q <= 0 || q > 100000000 {
			return sourceSubmission{}, fmt.Errorf("PO row %d: quantity must be 1..100000000", i+2)
		}
		if i == 0 {
			r.PONumber = row[0]
			r.StyleCode = row[1]
		} else if r.PONumber != row[0] || r.StyleCode != row[1] {
			return sourceSubmission{}, errors.New("one intake must contain exactly one buyer PO and one style")
		}
		skuKey := row[2] + "\x00" + row[3]
		if seenSku[skuKey] {
			return sourceSubmission{}, fmt.Errorf("PO row %d: duplicate color/size", i+2)
		}
		seenSku[skuKey] = true
		if r.OrderedQty > 100000000-q {
			return sourceSubmission{}, errors.New("total ordered quantity exceeds 100000000")
		}
		r.OrderedQty += q
		r.SKUs = append(r.SKUs, intakeSKU{Color: row[2], Size: row[3], UPC: row[5], Quantity: q})
	}
	seenBOM := map[string]bool{}
	fabric := false
	for i, row := range bomRows {
		if row[0] != r.StyleCode {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: style does not match buyer PO", i+2)
		}
		if err = checkCode("material SKU", row[1], 128); err != nil {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: %w", i+2, err)
		}
		cat := strings.ToUpper(row[2])
		if cat != "FABRIC" && cat != "TRIM" {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: category must be FABRIC or TRIM", i+2)
		}
		if cat == "FABRIC" {
			fabric = true
		}
		// Normalize heterogeneous labels once for every CSV, document, and LLM path.
		// Preserve the original CSV as immutable evidence; do not invent conversions.
		unit, unitErr := canonicalBuyerUOM(row[4])
		if unitErr != nil {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: %w", i+2, unitErr)
		}
		qty, e := strconv.ParseFloat(row[3], 64)
		if e != nil || math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 || qty > 1000000 {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: invalid positive consumption", i+2)
		}
		// Never silently round buyer-approved material quantities to three decimals.
		milli := math.Round(qty * 1000)
		if math.Abs(qty*1000-milli) > 0.000001 || milli < 1 {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: maximum 3 decimal places, minimum 0.001", i+2)
		}
		key := row[1] + "\x00" + cat + "\x00" + unit
		if seenBOM[key] {
			return sourceSubmission{}, fmt.Errorf("BOM row %d: duplicate material/category/UOM", i+2)
		}
		seenBOM[key] = true
		requiredMilli := int64(milli) * r.OrderedQty
		r.Materials = append(r.Materials, intakeMaterial{SKU: row[1], Category: cat, PerGarment: fmt.Sprintf("%.3f", float64(milli)/1000), UOM: unit, Required: fmt.Sprintf("%d.%03d", requiredMilli/1000, requiredMilli%1000)})
	}
	if !fabric {
		return sourceSubmission{}, errors.New("BOM must contain at least one FABRIC requirement")
	}
	// Domain-separated digest of original unmodified inputs. File order is significant.
	d := sha256.New()
	_, _ = d.Write([]byte("AGIPAREL-ORDER-INTAKE-V5\x00"))
	for _, v := range [][]byte{poRaw, bomRaw} {
		_, _ = d.Write([]byte(strconv.Itoa(len(v))))
		_, _ = d.Write([]byte{0})
		_, _ = d.Write(v)
	}
	r.SourceSHA256 = hex.EncodeToString(d.Sum(nil))
	return sourceSubmission{r, poRaw, bomRaw}, nil
}

func receiveIntake(w http.ResponseWriter, r *http.Request) (sourceSubmission, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 18<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return sourceSubmission{}, fmt.Errorf("invalid multipart form: %w", err)
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if len(r.MultipartForm.File["po_file"]) != 1 || len(r.MultipartForm.File["bom_file"]) != 1 || len(r.MultipartForm.File) != 2 {
		return sourceSubmission{}, errors.New("upload exactly one po_file and one bom_file")
	}
	poHeaders := []string{"po_number", "style_code", "color_code", "size_code", "ordered_qty", "upc"}
	bomHeaders := []string{"style_code", "material_sku", "category", "qty_per_garment", "uom"}
	po, e := readSourceTable(r.MultipartForm.File["po_file"][0], poHeaders, false)
	if e != nil {
		return sourceSubmission{}, e
	}
	bom, e := readSourceTable(r.MultipartForm.File["bom_file"][0], bomHeaders, false)
	if e != nil {
		return sourceSubmission{}, e
	}
	sub, e := parseIntake(po.CSV, bom.CSV, po.Name, bom.Name)
	if e != nil {
		return sourceSubmission{}, e
	}
	// Source identity and bytea evidence always reflect untouched uploaded files.
	if po.Spreadsheet || bom.Spreadsheet {
		d := sha256.New()
		_, _ = d.Write([]byte("AGIPAREL-ORDER-INTAKE-V5\x00"))
		for _, v := range [][]byte{po.Original, bom.Original} {
			_, _ = d.Write([]byte(strconv.Itoa(len(v))))
			_, _ = d.Write([]byte{0})
			_, _ = d.Write(v)
		}
		sub.Report.SourceSHA256 = hex.EncodeToString(d.Sum(nil))
	}
	sub.PO, sub.BOM = po.Original, bom.Original
	return sub, nil
}

func writeIntakeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func newOrderIntakeID() (string, error) {
	buf := make([]byte, 16)
	if _, e := rand.Read(buf); e != nil {
		return "", e
	}
	return "OI-" + hex.EncodeToString(buf), nil
}

func intakeTenant() (string, error) {
	if os.Getenv("ENV") != "development" {
		return "", errors.New("requires production tenant identity provider")
	}
	tenant := strings.TrimSpace(os.Getenv("AGIPAREL_OPERATOR_TENANT"))
	if err := checkCode("AGIPAREL_OPERATOR_TENANT", tenant, 64); err != nil {
		return "", err
	}
	return tenant, nil
}
func (s *EdgeServer) handleOrderIntake(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if s.db == nil {
		http.Error(w, "PostgreSQL not configured", 503)
		return
	}
	tenant, e := intakeTenant()
	if e != nil {
		http.Error(w, "Operator tenant is not configured", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if r.Method == http.MethodGet {
		s.readOrderIntakes(ctx, w, r, tenant)
		return
	}
	if r.URL.Query().Get("action") != "preview" && r.URL.Query().Get("action") != "stage" {
		http.Error(w, "action must be preview or stage", 400)
		return
	}
	sub, e := receiveIntake(w, r)
	if e != nil {
		http.Error(w, e.Error(), 400)
		return
	}
	if r.URL.Query().Get("action") == "preview" {
		writeIntakeJSON(w, 200, sub.Report)
		return
	}
	rep, reused, e := s.persistIntake(ctx, tenant, sub)
	if e != nil {
		http.Error(w, "Intake not saved; check database configuration", 503)
		return
	}
	writeIntakeJSON(w, map[bool]int{true: 200, false: 201}[reused], rep)
}
func (s *EdgeServer) persistIntake(ctx context.Context, tenant string, sub sourceSubmission) (intakeReport, bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return intakeReport{}, false, err
	}
	defer tx.Rollback()
	report, reused, err := persistIntakeInTx(ctx, tx, tenant, sub)
	if err != nil {
		return intakeReport{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return intakeReport{}, false, err
	}
	return report, reused, nil
}

func persistIntakeInTx(ctx context.Context, tx *sql.Tx, tenant string, sub sourceSubmission) (intakeReport, bool, error) {
	if _, e := tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id',$1,true)`, tenant); e != nil {
		return intakeReport{}, false, e
	}
	id, e := newOrderIntakeID()
	if e != nil {
		return intakeReport{}, false, e
	}
	return intake.PersistOrderIntakeTx(ctx, tx, tenant, id, sub.Report, sub.PO, sub.BOM)
}

type intakeListRow = intake.OrderListRow

func (s *EdgeServer) readOrderIntakes(ctx context.Context, w http.ResponseWriter, r *http.Request, tenant string) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id',$1,true)`, tenant); e != nil {
		http.Error(w, "Tenant context unavailable", 503)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id != "" {
		if !strings.HasPrefix(id, "OI-") || len(id) != 35 {
			http.Error(w, "Invalid intake ID", 400)
			return
		}
		rep, err := intake.LoadOrderIntakeDetail(ctx, tx, tenant, id)
		if errors.Is(err, intake.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "Query failed", 503)
			return
		}
		if e = tx.Commit(); e != nil {
			http.Error(w, "Database unavailable", 503)
			return
		}
		if !isCEOOrApprover(r) {
			for i := range rep.SKUs {
				rep.SKUs[i].UnitCost = ""
			}
			if len(rep.OrderDetails) > 0 {
				var od map[string]any
				if json.Unmarshal(rep.OrderDetails, &od) == nil && od != nil {
					delete(od, "unit_cost")
					delete(od, "retail_price")
					delete(od, "total_order_value")
					if cleaned, mErr := json.Marshal(od); mErr == nil {
						rep.OrderDetails = cleaned
					}
				}
			}
		}
		writeIntakeJSON(w, 200, rep)
		return
	}
	list, e := intake.ListOrderIntakes(ctx, tx, tenant)
	if e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	if e = tx.Commit(); e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	writeIntakeJSON(w, 200, map[string]any{"items": list, "count": len(list), "status": "PROPOSED_ONLY"})
}
