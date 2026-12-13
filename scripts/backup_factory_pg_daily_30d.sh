#!/usr/bin/env bash
# Author: Sunil Jain, CyberinQ LLC
# Automated daily PostgreSQL custom-format backup with integrity check, SHA-256, and >= 30-day retention.
set -Eeuo pipefail
umask 077

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$ROOT_DIR/.env"
  set +a
fi

BACKUP_DIR="${AGIPAREL_BACKUP_DIR:-$ROOT_DIR/data/backups/postgres}"
RETENTION_DAYS="${AGIPAREL_BACKUP_RETENTION_DAYS:-30}"

if [[ "${1:-}" == "--install-cron" || "${1:-}" == "--install-schedule" ]]; then
  mkdir -p "$BACKUP_DIR"
  if [[ "$(uname -s)" == "Darwin" ]]; then
    PLIST_DIR="$HOME/Library/LaunchAgents"
    PLIST_PATH="$PLIST_DIR/com.cyberinq.agiparel.pgbackup.plist"
    mkdir -p "$PLIST_DIR"
    cat <<PLIST > "$PLIST_PATH"
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.cyberinq.agiparel.pgbackup</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/bash</string>
    <string>$ROOT_DIR/scripts/backup_factory_pg_daily_30d.sh</string>
  </array>
  <key>StartCalendarInterval</key>
  <dict>
    <key>Hour</key>
    <integer>2</integer>
    <key>Minute</key>
    <integer>15</integer>
  </dict>
  <key>StandardOutPath</key>
  <string>$BACKUP_DIR/backup.log</string>
  <key>StandardErrorPath</key>
  <string>$BACKUP_DIR/backup.log</string>
</dict>
</plist>
PLIST
    launchctl bootout "gui/$(id -u)/com.cyberinq.agiparel.pgbackup" 2>/dev/null || true
    launchctl bootstrap "gui/$(id -u)" "$PLIST_PATH"
    echo "PASS: Installed macOS launchd daily 02:15 backup agent -> $PLIST_PATH (retention: ${RETENTION_DAYS} days)"
  else
    CRON_LINE="15 2 * * * /bin/bash \"$ROOT_DIR/scripts/backup_factory_pg_daily_30d.sh\" >> \"$BACKUP_DIR/backup.log\" 2>&1"
    (crontab -l 2>/dev/null | grep -Fv "backup_factory_pg_daily_30d.sh"; echo "$CRON_LINE") | crontab -
    echo "PASS: Installed daily 02:15 cron job -> $BACKUP_DIR (retention: ${RETENTION_DAYS} days)"
  fi
  exit 0
fi

mkdir -p "$BACKUP_DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
TMP_FILE="$(mktemp "$BACKUP_DIR/.agiparel_${STAMP}.dump.part.XXXXXXXX")"
FINAL_FILE="$BACKUP_DIR/agiparel_${STAMP}.dump"
trap 'rm -f -- "$TMP_FILE"' EXIT

PG_CID=""
if command -v docker >/dev/null 2>&1; then
  if [[ -f "$ROOT_DIR/compose/docker-compose.dev.yml" ]]; then
    PG_CID="$(docker compose --env-file "$ROOT_DIR/.env" -f "$ROOT_DIR/compose/docker-compose.dev.yml" ps -q postgres 2>/dev/null | head -n 1 || true)"
  fi
  if [[ -z "$PG_CID" ]]; then
    PG_CID="$(docker ps --filter "name=postgres" --format '{{.ID}}' 2>/dev/null | head -n 1 || true)"
  fi
fi

if [[ -n "$PG_CID" ]]; then
  docker exec "$PG_CID" sh -c 'pg_dump -Fc -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}" --no-owner --no-privileges' > "$TMP_FILE"
  [[ -s "$TMP_FILE" ]] || { echo "ERROR: empty backup from container $PG_CID" >&2; exit 1; }
  docker exec -i "$PG_CID" pg_restore --list >/dev/null < "$TMP_FILE"
elif command -v pg_dump >/dev/null 2>&1 && [[ -n "${DATABASE_URL:-}" ]]; then
  pg_dump -Fc "$DATABASE_URL" --no-owner --no-privileges --file "$TMP_FILE"
  [[ -s "$TMP_FILE" ]] || { echo "ERROR: empty backup from DATABASE_URL" >&2; exit 1; }
  pg_restore --list "$TMP_FILE" >/dev/null
else
  echo "ERROR: No running postgres container or DATABASE_URL found." >&2
  exit 1
fi

chmod 600 "$TMP_FILE"
mv "$TMP_FILE" "$FINAL_FILE"
if command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "$FINAL_FILE" > "${FINAL_FILE}.sha256"
else
  sha256sum "$FINAL_FILE" > "${FINAL_FILE}.sha256"
fi

# Prune backups older than RETENTION_DAYS (default 30 days)
find "$BACKUP_DIR" -maxdepth 1 -type f \( -name "agiparel_*.dump" -o -name "agiparel_*.dump.sha256" -o -name "agiparel_*.sql.gz" -o -name "agiparel_*.sql.gz.sha256" \) -mtime +"$RETENTION_DAYS" -delete
echo "PASS: Backup verified & written to $FINAL_FILE (retention: ${RETENTION_DAYS} days)"
