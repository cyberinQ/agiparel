package sqlguard

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type CatalogInspector struct {
	db       *sql.DB
	tenantID string
}

func NewCatalogInspector(db *sql.DB, tenantID ...string) *CatalogInspector {
	tID := "TENANT_DEFAULT"
	if len(tenantID) > 0 && strings.TrimSpace(tenantID[0]) != "" {
		tID = strings.TrimSpace(tenantID[0])
	}
	return &CatalogInspector{db: db, tenantID: tID}
}

func (c *CatalogInspector) InspectCatalog(ctx context.Context, tableName string) (string, error) {
	if c.db == nil {
		return "", errors.New("database connection is nil")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if strings.TrimSpace(tableName) == "" {
		rows, err := c.db.QueryContext(queryCtx, `
			SELECT table_name
			FROM information_schema.tables
			WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
			ORDER BY table_name;
		`)
		if err != nil {
			return "", err
		}
		defer rows.Close()

		tables := make([]string, 0)
		for rows.Next() {
			var tbl string
			if err := rows.Scan(&tbl); err == nil {
				tables = append(tables, tbl)
			}
		}
		if err := rows.Err(); err != nil {
			return "", err
		}
		out, _ := json.Marshal(map[string]interface{}{"public_tables": tables})
		return string(out), nil
	}

	rows, err := c.db.QueryContext(queryCtx, `
		SELECT column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1
		ORDER BY ordinal_position;
	`, tableName)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	type ColumnInfo struct {
		Column   string `json:"column"`
		Type     string `json:"type"`
		Nullable string `json:"nullable"`
	}
	cols := make([]ColumnInfo, 0)
	for rows.Next() {
		var col, dtype, nullable string
		if err := rows.Scan(&col, &dtype, &nullable); err == nil {
			cols = append(cols, ColumnInfo{Column: col, Type: dtype, Nullable: nullable})
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]interface{}{
		"table":   tableName,
		"columns": cols,
	})
	return string(out), nil
}

func (c *CatalogInspector) ExecuteSafeSQL(ctx context.Context, query string) (string, error) {
	if c.db == nil {
		return "", errors.New("database connection is nil")
	}

	cleanQuery := strings.TrimSpace(query)
	cleanQuery = strings.TrimRight(cleanQuery, "; \t\n\r")
	upper := strings.ToUpper(cleanQuery)

	if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "WITH") {
		return "", fmt.Errorf("SECURITY_ERROR: Only SELECT or WITH...SELECT queries are permitted (received: %s)", cleanQuery)
	}
	if strings.HasPrefix(upper, "WITH") && !hasWholeWord(upper, "SELECT") {
		return "", errors.New("SECURITY_ERROR: CTE query must terminate in a SELECT statement")
	}

	destructiveTokens := []string{
		"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "TRUNCATE", "GRANT", "REVOKE",
		"COPY", "EXECUTE", "PREPARE", "DEALLOCATE", "CALL", "DO", "LOCK", "VACUUM",
		"PG_SLEEP", "PG_READ_FILE", "PG_READ_BINARY_FILE", "PG_STAT_FILE", "PG_LS_DIR",
		"LO_IMPORT", "LO_EXPORT", "DBLINK", "SET_CONFIG", "QUERY_TO_XML", "XMLTABLE",
		"PG_TERMINATE_BACKEND", "PG_CANCEL_BACKEND", "PG_RELOAD_CONF",
	}
	for _, tok := range destructiveTokens {
		if hasWholeWord(upper, tok) {
			return "", fmt.Errorf("SECURITY_ERROR: Query contains forbidden token: '%s'", tok)
		}
	}

	if strings.Contains(cleanQuery, ";") {
		return "", errors.New("SECURITY_ERROR: Stacked queries with ';' are forbidden")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	tx, err := c.db.BeginTx(queryCtx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", fmt.Errorf("SQL_TX_ERROR: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(queryCtx, "SET LOCAL statement_timeout = '4000ms'"); err != nil {
		return "", fmt.Errorf("SQL_TIMEOUT_ERROR: %w", err)
	}
	if _, err := tx.ExecContext(queryCtx, "SET LOCAL lock_timeout = '1500ms'"); err != nil {
		return "", fmt.Errorf("SQL_LOCK_TIMEOUT_ERROR: %w", err)
	}
	if _, err := tx.ExecContext(queryCtx, "SELECT set_config('app.current_tenant_id', $1, true)", c.tenantID); err != nil {
		return "", fmt.Errorf("RLS_CONTEXT_ERROR: %w", err)
	}

	boundedQuery := fmt.Sprintf("SELECT * FROM (\n%s\n) AS q LIMIT 100", cleanQuery)
	rows, err := tx.QueryContext(queryCtx, boundedQuery)
	if err != nil {
		return "", fmt.Errorf("SQL_ERROR: %w", err)
	}
	defer rows.Close()

	colNames, err := rows.Columns()
	if err != nil {
		return "", err
	}

	results := make([]map[string]interface{}, 0)
	for rows.Next() {
		colVals := make([]interface{}, len(colNames))
		colPointers := make([]interface{}, len(colNames))
		for i := range colVals {
			colPointers[i] = &colVals[i]
		}
		if err := rows.Scan(colPointers...); err != nil {
			return "", err
		}
		rowMap := make(map[string]interface{})
		for i, col := range colNames {
			val := colVals[i]
			if b, ok := val.([]byte); ok {
				rowMap[col] = string(b)
			} else {
				rowMap[col] = val
			}
		}
		results = append(results, rowMap)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}

	data, err := json.Marshal(results)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func hasWholeWord(s, word string) bool {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '(' || r == ')' || r == ','
	})
	for _, f := range fields {
		if f == word {
			return true
		}
	}
	return false
}
