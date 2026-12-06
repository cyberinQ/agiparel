// Author: Sunil Jain, 2026-10-27 — Preserve immutable revisions; identify duplicate bytes before repeated scanning.
// Gate 06.5-A: tenant-pinned, review-only universal source intake gateway.
// A separate document-intake worker consumes durable queued jobs.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/document-intake/extract"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/intake"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/web"
)

type docSummary = intake.DocSummary

type docUploadResult struct {
	Items       []docSummary `json:"items"`
	Errors      []string     `json:"errors"`
	ReviewState string       `json:"review_state"`
}

func docJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func randomDocID() (string, error) {
	var b [16]byte
	_, e := rand.Read(b[:])
	return "DOC-" + hex.EncodeToString(b[:]), e
}

func acceptableDocumentName(name string) bool {
	if name == "" || len(name) > 255 || strings.ContainsAny(name, "/\\\x00\r\n") || filepath.Base(name) != name {
		return false
	}
	return !strings.HasPrefix(name, ".")
}

func (s *EdgeServer) docTransaction(ctx context.Context, tenant string) (*sql.Tx, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id',$1,true)`, tenant); e != nil {
		_ = tx.Rollback()
		return nil, e
	}
	return tx, nil
}

func (s *EdgeServer) existingDocument(ctx context.Context, tenant string, data []byte) (docSummary, bool, error) {
	var item docSummary
	hash := sha256.Sum256(data)
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		return item, false, err
	}
	defer tx.Rollback()
	item, found, err := intake.FindDocumentBySHA(ctx, tx, tenant, hex.EncodeToString(hash[:]))
	if err != nil || !found {
		return item, found, err
	}
	if err = tx.Commit(); err != nil {
		return item, false, err
	}
	return item, true, nil
}

func (s *EdgeServer) saveDocument(ctx context.Context, tenant, name string, data []byte) (docSummary, error) {
	var item docSummary
	format, media := extract.Detect(name, data)
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	id, e := randomDocID()
	if e != nil {
		return item, e
	}
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		return item, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, tenant+"/"+strings.ToLower(name)); e != nil {
		return item, e
	}
	item, e = intake.SaveDocumentTx(ctx, tx, tenant, id, name, media, format, hash, data)
	if e != nil {
		return item, e
	}
	if e = tx.Commit(); e != nil {
		return item, e
	}
	return item, nil
}

func (s *EdgeServer) handleDocumentUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	tenant, e := intakeTenant()
	if e != nil {
		http.Error(w, "Operator tenant not configured", 503)
		return
	}
	if s.db == nil {
		http.Error(w, "PostgreSQL unavailable", 503)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 60<<20)
	if e = r.ParseMultipartForm(8 << 20); e != nil {
		http.Error(w, "Cannot read multipart upload (maximum request 60 MiB)", 413)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["files"]) == 0 || len(r.MultipartForm.File["files"]) > 10 {
		http.Error(w, "Upload 1–10 original documents in files field", 400)
		return
	}
	w.Header().Set("X-Agiparel-Upload-Build", "20261027.v9")
	response := docUploadResult{Items: []docSummary{}, Errors: []string{}, ReviewState: "UNREVIEWED"}
	for _, h := range r.MultipartForm.File["files"] {
		name := h.Filename
		if !acceptableDocumentName(name) || h.Size < 1 || h.Size > extract.MaxBytes {
			response.Errors = append(response.Errors, fmt.Sprintf("%q: invalid name or size (20 MiB per file)", name))
			continue
		}
		f, er := h.Open()
		if er != nil {
			response.Errors = append(response.Errors, fmt.Sprintf("%q: cannot open", name))
			continue
		}
		data, er := io.ReadAll(io.LimitReader(f, extract.MaxBytes+1))
		_ = f.Close()
		if er != nil || len(data) > extract.MaxBytes || len(data) == 0 {
			response.Errors = append(response.Errors, fmt.Sprintf("%q: upload too large or unreadable", name))
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		old, found, lookupErr := s.existingDocument(ctx, tenant, data)
		if lookupErr != nil {
			cancel()
			response.Errors = append(response.Errors, fmt.Sprintf("%q: cannot check existing files; retry later", name))
			continue
		}
		if found {
			cancel()
			response.Items = append(response.Items, old)
			continue
		}
		if scanErr := checkDocumentSafety(ctx, name, data); scanErr != nil {
			cancel()
			response.Errors = append(response.Errors, fmt.Sprintf("%q: %s", name, scanErr.Error()))
			continue
		}
		item, er := s.saveDocument(ctx, tenant, name, data)
		cancel()
		if er != nil {
			response.Errors = append(response.Errors, fmt.Sprintf("%q: database staging failed", name))
			continue
		}
		response.Items = append(response.Items, item)
	}
	code := http.StatusAccepted
	if len(response.Items) == 0 {
		code = http.StatusBadRequest
	}
	docJSON(w, code, response)
}

func (s *EdgeServer) handleDocuments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, e := intakeTenant()
	if e != nil {
		http.Error(w, "Operator tenant not configured", 503)
		return
	}
	if s.db == nil {
		http.Error(w, "PostgreSQL unavailable", 503)
		return
	}
	pageSize, e := docPageSize(r.URL.Query().Get("limit"))
	if e != nil {
		http.Error(w, e.Error(), http.StatusBadRequest)
		return
	}
	cursor, e := docCursorDecode(r.URL.Query().Get("cursor"))
	if e != nil {
		http.Error(w, e.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	defer tx.Rollback()
	items, hasMore, e := intake.ListDocumentsPage(ctx, tx, tenant, docNullableTime(cursor.CapturedAt), cursor.ID, pageSize)
	if e != nil {
		http.Error(w, "Document list unavailable", 503)
		return
	}
	next := ""
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		next = docCursorEncode(last.CapturedAt, last.ID)
	}
	if e = tx.Commit(); e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	docJSON(w, 200, map[string]any{"items": items, "tenant": tenant, "review_state": "UNREVIEWED", "next_cursor": next, "has_more": hasMore, "page_limit": pageSize})
}

func (s *EdgeServer) handleDocumentDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	tenant, e := intakeTenant()
	if e != nil {
		http.Error(w, "Operator tenant not configured", 503)
		return
	}
	if s.db == nil {
		http.Error(w, "PostgreSQL unavailable", 503)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/documents/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || len(parts) > 2 || !strings.HasPrefix(parts[0], "DOC-") || len(parts[0]) != 36 {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	for _, c := range id[4:] {
		if !strings.ContainsRune("0123456789abcdef", c) {
			http.NotFound(w, r)
			return
		}
	}
	action := "detail"
	if len(parts) == 2 {
		action = parts[1]
	}
	if action != "detail" && action != "source" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	defer tx.Rollback()
	item, e := intake.LoadDocumentSummary(ctx, tx, tenant, id)
	if errors.Is(e, intake.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	if action == "source" {
		data, e := intake.LoadDocumentOriginal(ctx, tx, tenant, id)
		if e != nil {
			http.Error(w, "Cannot retrieve original", 503)
			return
		}
		if e = tx.Commit(); e != nil {
			http.Error(w, "Database unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", item.Filename))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
		return
	}
	after, err := docSegmentAfter(r.URL.Query().Get("after_ordinal"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	segments, hasMore, e := intake.ListDocumentSegments(ctx, tx, tenant, id, after, docSegmentsPageMax)
	if e != nil {
		http.Error(w, "Segments unavailable", 503)
		return
	}
	if e = tx.Commit(); e != nil {
		http.Error(w, "Database unavailable", 503)
		return
	}
	nextOrdinal := 0
	if hasMore && len(segments) > 0 {
		nextOrdinal = segments[len(segments)-1].Ordinal
	}
	docJSON(w, 200, map[string]any{"document": item, "segments": segments, "segment_limit": docSegmentsPageMax, "has_more_segments": hasMore, "next_ordinal": nextOrdinal, "evidence_state": "UNREVIEWED", "ready_for_order_intake": false})
}

func (s *EdgeServer) handleDocumentWorkspace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if _, err := intakeTenant(); err != nil {
		http.Error(w, "Document inbox is unavailable until workforce identity and tenant-scoped authorization are provisioned", http.StatusServiceUnavailable)
		return
	}
	data, e := web.GetDocumentsHTML()
	if e != nil {
		http.Error(w, "Documents workspace unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
