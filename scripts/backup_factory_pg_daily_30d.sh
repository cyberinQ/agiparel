#!/usr/bin/env bash
# Author: Sunil Jain, CyberinQ LLC
# Automated daily PostgreSQL backup with SHA-256 verification and >= 30-day retention.
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BACKUP_DIR="${AGIPAREL_BACKUP_DIR:-$ROOT_DIR/data/backups/postgres}"
RETENTION_DAYS="${AGIPAREL_BACKUP_RETENTION_DAYS:-30}"
PG_CONTAINER="${AGIPAREL_PG_CONTAINER:-agiparel-postgres}"
PG_DB="${POSTGRES_DB:-agiparel}"
PG_USER="${POSTGRES_USER:-agiparel}"

if [[ "${1:-}" == "--install-cron" ]]; then
  CRON_LINE="15 2 * * * /bin/bash \"$ROOT_DIR/scripts/backup_factory_pg_daily_30d.sh\" >> \"$BACKUP_DIR/backup.log\" 2>&1"
  mkdir -p "$BACKUP_DIR"
  (crontab -l 2>/dev/null | grep -Fv "backup_factory_pg_daily_30d.sh"; echo "$CRON_LINE") | crontab -
  echo "Installed daily 02:15 backup cron job with ${RETENTION_DAYS}-day retention -> $BACKUP_DIR"
  exit 0
fi

mkdir -p "$BACKUP_DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
TMP_FILE="$BACKUP_DIR/.agiparel_${STAMP}.sql.gz.tmp"
FINAL_FILE="$BACKUP_DIR/agiparel_${STAMP}.sql.gz"

if docker ps --format '{{.Names}}' | grep -qx "$PG_CONTAINER"; then
  docker exec "$PG_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" --no-owner --no-privileges | gzip -9 > "$TMP_FILE"
elif command -v pg_dump >/dev/null 2>&1 && [[ -n "${DATABASE_URL:-}" ]]; then
  pg_dump "$DATABASE_URL" --no-owner --no-privileges | gzip -9 > "$TMP_FILE"
else
  echo "ERROR: Neither running container $PG_CONTAINER nor pg_dump + DATABASE_URL is available." >&2
  exit 1
fi

mv "$TMP_FILE" "$FINAL_FILE"
shasum -a 256 "$FINAL_FILE" > "${FINAL_FILE}.sha256"

# Prune backups older than RETENTION_DAYS (default 30 days)
find "$BACKUP_DIR" -maxdepth 1 -type f \( -name "agiparel_*.sql.gz" -o -name "agiparel_*.sql.gz.sha256" \) -mtime +"$RETENTION_DAYS" -delete
echo "PASS: Backup written to $FINAL_FILE (retention: ${RETENTION_DAYS} days)"
