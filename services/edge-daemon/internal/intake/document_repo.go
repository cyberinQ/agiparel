// Author: Sunil Jain, CyberinQ LLC
// Domain repository for universal document source intake, keyset pagination, and extracted segments.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package intake

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrNotFound = errors.New("intake: record not found")

type DocSummary struct {
	ID             string    `json:"id"`
	Filename       string    `json:"filename"`
	Format         string    `json:"format"`
	MediaType      string    `json:"media_type"`
	Bytes          int       `json:"bytes"`
	SHA256         string    `json:"sha256"`
	Status         string    `json:"status"`
	Outcome        string    `json:"outcome"`
	Segments       int       `json:"segment_count"`
	CapturedAt     time.Time `json:"captured_at"`
	AlreadyPresent bool      `json:"already_present,omitempty"`
	NewVersion     bool      `json:"new_version,omitempty"`
	Version        int       `json:"version,omitempty"`
	VersionCount   int       `json:"version_count,omitempty"`
	CurrentVersion bool      `json:"current_version"`
}

type DocSegment struct {
	Ordinal int             `json:"ordinal"`
	Kind    string          `json:"kind"`
	Locator json.RawMessage `json:"locator"`
	Content string          `json:"content"`
}

func FindDocumentBySHA(ctx context.Context, tx *sql.Tx, tenant, shaHex string) (DocSummary, bool, error) {
	var item DocSummary
	err := tx.QueryRowContext(ctx, `
		SELECT d.id, d.filename, d.format, d.media_type, d.byte_length, d.sha256,
		       j.status, j.outcome, j.segment_count, d.captured_at
		FROM document_sources_v65 d
		JOIN document_jobs_v65 j ON j.tenant_id=d.tenant_id AND j.document_id=d.id
		WHERE d.tenant_id=$1 AND d.sha256=$2`, tenant, shaHex).Scan(
		&item.ID, &item.Filename, &item.Format, &item.MediaType, &item.Bytes, &item.SHA256,
		&item.Status, &item.Outcome, &item.Segments, &item.CapturedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return item, false, nil
	}
	if err != nil {
		return item, false, err
	}
	if err = tx.QueryRowContext(ctx, `
		SELECT count(*), count(*) FILTER (WHERE captured_at < $3 OR (captured_at=$3 AND id <= $4))
		FROM document_sources_v65
		WHERE tenant_id=$1 AND lower(filename)=lower($2)`,
		tenant, item.Filename, item.CapturedAt, item.ID).Scan(&item.VersionCount, &item.Version); err != nil {
		return item, false, err
	}
	item.CurrentVersion = item.Version == item.VersionCount
	item.AlreadyPresent = true
	return item, true, nil
}

func SaveDocumentTx(ctx context.Context, tx *sql.Tx, tenant, id, name, media, format, shaHex string, data []byte) (DocSummary, error) {
	var item DocSummary
	var previous int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM document_sources_v65
		WHERE tenant_id=$1 AND lower(filename)=lower($2)`, tenant, name).Scan(&previous); err != nil {
		return item, err
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO document_sources_v65(tenant_id, id, filename, media_type, format, byte_length, sha256, original)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT(tenant_id, sha256) DO NOTHING`,
		tenant, id, name, media, format, len(data), shaHex, data)
	if err != nil {
		return item, err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		item.AlreadyPresent = true
		if err = tx.QueryRowContext(ctx, `
			SELECT id FROM document_sources_v65
			WHERE tenant_id=$1 AND sha256=$2`, tenant, shaHex).Scan(&id); err != nil {
			return item, err
		}
	} else {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO document_jobs_v65(tenant_id, document_id) VALUES($1,$2)`, tenant, id); err != nil {
			return item, err
		}
	}
	if err = tx.QueryRowContext(ctx, `
		SELECT d.id, d.filename, d.format, d.media_type, d.byte_length, d.sha256,
		       j.status, j.outcome, j.segment_count, d.captured_at
		FROM document_sources_v65 d
		JOIN document_jobs_v65 j ON j.tenant_id=d.tenant_id AND j.document_id=d.id
		WHERE d.tenant_id=$1 AND d.id=$2`, tenant, id).Scan(
		&item.ID, &item.Filename, &item.Format, &item.MediaType, &item.Bytes, &item.SHA256,
		&item.Status, &item.Outcome, &item.Segments, &item.CapturedAt); err != nil {
		return item, err
	}
	if n == 0 {
		if err = tx.QueryRowContext(ctx, `
			SELECT count(*), count(*) FILTER (WHERE captured_at < $3 OR (captured_at=$3 AND id <= $4))
			FROM document_sources_v65
			WHERE tenant_id=$1 AND lower(filename)=lower($2)`,
			tenant, item.Filename, item.CapturedAt, item.ID).Scan(&item.VersionCount, &item.Version); err != nil {
			return item, err
		}
	} else {
		item.Version = previous + 1
		item.VersionCount = item.Version
		item.NewVersion = previous > 0
	}
	item.CurrentVersion = item.Version == item.VersionCount
	return item, nil
}

func ListDocumentsPage(ctx context.Context, tx *sql.Tx, tenant string, cursorTime any, cursorID string, pageSize int) ([]DocSummary, bool, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH numbered AS (
			SELECT d.tenant_id, d.id, d.filename, d.format, d.media_type, d.byte_length, d.sha256, d.captured_at,
			       ROW_NUMBER() OVER(PARTITION BY lower(d.filename) ORDER BY d.captured_at, d.id) AS version,
			       COUNT(*) OVER(PARTITION BY lower(d.filename)) AS version_count
			FROM document_sources_v65 d WHERE d.tenant_id=$1
		)
		SELECT d.id, d.filename, d.format, d.media_type, d.byte_length, d.sha256,
		       j.status, j.outcome, j.segment_count, d.captured_at,
		       d.version, d.version_count, (d.version=d.version_count) AS current_version
		FROM numbered d
		JOIN document_jobs_v65 j ON j.tenant_id=d.tenant_id AND j.document_id=d.id
		WHERE ($2::timestamptz IS NULL OR (d.captured_at, d.id) < ($2::timestamptz, $3::text))
		ORDER BY d.captured_at DESC, d.id DESC LIMIT $4`, tenant, cursorTime, cursorID, pageSize+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := make([]DocSummary, 0, pageSize+1)
	for rows.Next() {
		var item DocSummary
		if err = rows.Scan(&item.ID, &item.Filename, &item.Format, &item.MediaType, &item.Bytes, &item.SHA256,
			&item.Status, &item.Outcome, &item.Segments, &item.CapturedAt,
			&item.Version, &item.VersionCount, &item.CurrentVersion); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	return items, hasMore, nil
}

func LoadDocumentSummary(ctx context.Context, tx *sql.Tx, tenant, id string) (DocSummary, error) {
	var item DocSummary
	err := tx.QueryRowContext(ctx, `
		SELECT d.id, d.filename, d.format, d.media_type, d.byte_length, d.sha256,
		       j.status, j.outcome, j.segment_count, d.captured_at
		FROM document_sources_v65 d
		JOIN document_jobs_v65 j ON j.tenant_id=d.tenant_id AND j.document_id=d.id
		WHERE d.tenant_id=$1 AND d.id=$2`, tenant, id).Scan(
		&item.ID, &item.Filename, &item.Format, &item.MediaType, &item.Bytes, &item.SHA256,
		&item.Status, &item.Outcome, &item.Segments, &item.CapturedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	return item, err
}

func LoadDocumentOriginal(ctx context.Context, tx *sql.Tx, tenant, id string) ([]byte, error) {
	var data []byte
	err := tx.QueryRowContext(ctx, `
		SELECT original FROM document_sources_v65
		WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&data)
	return data, err
}

func ListDocumentSegments(ctx context.Context, tx *sql.Tx, tenant, id string, afterOrdinal, pageMax int) ([]DocSegment, bool, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT ordinal, kind, locator, content
		FROM document_segments_v65
		WHERE tenant_id=$1 AND document_id=$2 AND ordinal > $3
		ORDER BY ordinal LIMIT $4`, tenant, id, afterOrdinal, pageMax+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	segments := []DocSegment{}
	for rows.Next() {
		var v DocSegment
		var locator []byte
		if err = rows.Scan(&v.Ordinal, &v.Kind, &locator, &v.Content); err != nil {
			return nil, false, err
		}
		v.Locator = json.RawMessage(locator)
		segments = append(segments, v)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(segments) > pageMax
	if hasMore {
		segments = segments[:pageMax]
	}
	return segments, hasMore, nil
}
