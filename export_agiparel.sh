#!/usr/bin/env bash
# Author: Sunil Jain, December 18, 2026
# Purpose: Create a complete, auditable, Gemini-ready AgiParel source export.

set -Eeuo pipefail
cd "$(git rev-parse --show-toplevel)"

python3 - <<'PY'
import csv
import hashlib
import os
import subprocess
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path.cwd()
OUT = ROOT / "gemini_export"
MAX_BYTES = 1_800_000

OUT.mkdir(exist_ok=True)

SOURCE_EXTENSIONS = {
    ".go", ".py", ".pyi", ".sql", ".js", ".jsx", ".ts", ".tsx",
    ".mjs", ".cjs", ".html", ".css", ".scss", ".json",
    ".yml", ".yaml", ".sh", ".bash", ".toml", ".md", ".txt",
    ".proto", ".mod", ".sum", ".xml", ".conf", ".ini",
    ".properties", ".graphql", ".gql", ".prisma", ".tf",
    ".h", ".hpp", ".c", ".cc", ".cpp", ".rs", ".java",
    ".kt", ".swift", ".rb", ".php", ".vue", ".svelte",
    ".env.example", ".example", ".lock",
}

SOURCE_NAMES = {
    "Dockerfile", "Makefile", "Containerfile",
    "Procfile", "Justfile", "Taskfile",
    "requirements.txt", "Pipfile", "Pipfile.lock",
    "pyproject.toml", "package.json", "package-lock.json",
    "pnpm-lock.yaml", "yarn.lock", "go.mod", "go.sum",
    ".gitignore", ".dockerignore", ".gitattributes",
}

EXCLUDED_DIRS = {
    ".git", "vendor", "node_modules", "gemini_export",
    ".venv", "venv", ".science-env", "__pycache__",
    ".pytest_cache", ".mypy_cache", ".ruff_cache",
    "dist", "build", ".next", ".nuxt", "coverage",
    ".terraform", ".idea", ".vscode",
}

SECRET_NAMES = {
    ".env", ".env.local", ".env.production",
    "id_rsa", "id_ed25519", "credentials",
    "secrets.yaml", "secrets.yml",
}

def run_git(*args):
    return subprocess.check_output(
        ["git", *args], cwd=ROOT, stderr=subprocess.DEVNULL
    ).decode("utf-8", errors="replace").strip()

def reason_for_skip(path):
    p = Path(path)
    parts = p.parts
    name = p.name.lower()

    if any(part in EXCLUDED_DIRS for part in parts):
        return "generated/dependency/cache directory"

    if any("agiparel-sop2-backup" in part.lower() for part in parts):
        return "historical backup"

    if name in SECRET_NAMES:
        return "potential secret or credential"

    if name.startswith(".env.") and name not in {
        ".env.example", ".env.sample", ".env.template"
    }:
        return "environment file may contain secrets"

    if name.endswith((".pem", ".key", ".p12", ".pfx", ".jks")):
        return "private key or certificate"

    if name.endswith((
        ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico",
        ".pdf", ".zip", ".gz", ".sqlite", ".db", ".dylib",
        ".so", ".a", ".o", ".class", ".wasm", ".mp4",
        ".mov", ".mp3", ".woff", ".woff2", ".ttf", ".otf",
        ".map", ".min.js"
    )):
        return "binary or generated asset"

    if name.endswith((".lock",)) and name not in {
        "package-lock.json", "pipfile.lock"
    } and p.suffix == ".lock":
        # Keep recognized dependency lockfiles; omit other lock artifacts.
        if name not in {"yarn.lock", "poetry.lock", "uv.lock"}:
            return "unrecognized lock artifact"

    if name in SOURCE_NAMES:
        return None

    if name.startswith("dockerfile"):
        return None

    if p.suffix.lower() in SOURCE_EXTENSIONS:
        return None

    if ".github/workflows" in path.replace("\\", "/"):
        return None

    return "outside source/configuration file selection"

def split_text(text, max_bytes):
    """Split text at Unicode character boundaries."""
    parts = []
    current = []
    current_size = 0

    for line in text.splitlines(keepends=True):
        line_size = len(line.encode("utf-8"))

        if line_size > max_bytes:
            if current:
                parts.append("".join(current))
                current, current_size = [], 0

            fragment = []
            fragment_size = 0
            for char in line:
                size = len(char.encode("utf-8"))
                if fragment_size + size > max_bytes:
                    parts.append("".join(fragment))
                    fragment, fragment_size = [], 0
                fragment.append(char)
                fragment_size += size

            if fragment:
                parts.append("".join(fragment))
            continue

        if current_size + line_size > max_bytes:
            parts.append("".join(current))
            current, current_size = [], 0

        current.append(line)
        current_size += line_size

    if current:
        parts.append("".join(current))

    return parts or [""]

def write_chunks(files):
    chunks = []
    current = bytearray()

    def start_chunk(number):
        return bytearray(
            "AGIPAREL REPOSITORY SOURCE EXPORT\n"
            f"Repository: {ROOT}\n"
            f"Chunk: {number}\n"
            f"Generated: {datetime.now(timezone.utc).isoformat()}\n"
            "==============================================\n"
            .encode("utf-8")
        )

    current = start_chunk(1)

    for path, content in files:
        # Leave ample room for the per-file header.
        payload_limit = MAX_BYTES - 4096
        pieces = split_text(content, payload_limit)
        total_parts = len(pieces)

        for index, piece in enumerate(pieces, 1):
            header = (
                "\n\n============================================================\n"
                f"FILE: {path}\n"
                f"PART: {index}/{total_parts}\n"
                "============================================================\n"
            ).encode("utf-8")

            block = header + piece.encode("utf-8") + b"\n"

            if len(block) + len(start_chunk(999999)) > MAX_BYTES:
                raise RuntimeError(f"Chunk sizing failure: {path}")

            if len(current) + len(block) > MAX_BYTES:
                chunks.append(current)
                current = start_chunk(len(chunks) + 1)

            current.extend(block)

    if current:
        chunks.append(current)

    for old in OUT.glob("agiparel_[0-9][0-9][0-9].txt"):
        old.unlink()

    for i, chunk in enumerate(chunks, 1):
        if len(chunk) > MAX_BYTES:
            raise RuntimeError(f"Chunk {i} exceeds maximum size")
        (OUT / f"agiparel_{i:03d}.txt").write_bytes(chunk)

    return chunks

# Tracked and untracked, non-ignored files.
paths = run_git("ls-files", "-co", "--exclude-standard").splitlines()
paths = sorted(set(paths))

included = []
skipped = []

for relative in paths:
    path = Path(relative)

    reason = reason_for_skip(relative)
    if reason:
        skipped.append((relative, reason))
        continue

    full_path = ROOT / path

    if not full_path.is_file():
        skipped.append((relative, "not a regular file"))
        continue

    try:
        raw = full_path.read_bytes()
        if b"\x00" in raw:
            skipped.append((relative, "binary content"))
            continue
        content = raw.decode("utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        skipped.append((relative, f"unreadable/non-UTF8: {exc}"))
        continue

    included.append((relative, content, raw))

# Deterministic manifest with SHA-256 integrity checks.
manifest_path = OUT / "agiparel_manifest.csv"
with manifest_path.open("w", newline="", encoding="utf-8") as f:
    writer = csv.writer(f)
    writer.writerow(["path", "bytes", "sha256"])
    for relative, content, raw in included:
        writer.writerow([
            relative,
            len(raw),
            hashlib.sha256(raw).hexdigest()
        ])

# Explicit exclusions; no silent omissions.
with (OUT / "agiparel_exclusions.csv").open(
    "w", newline="", encoding="utf-8"
) as f:
    writer = csv.writer(f)
    writer.writerow(["path", "reason"])
    writer.writerows(skipped)

# Generate source chunks.
chunks = write_chunks([
    (relative, content)
    for relative, content, raw in included
])

# Repository structure and Git state.
structure = []
for base, dirs, filenames in os.walk(ROOT):
    dirs[:] = sorted(
        d for d in dirs
        if d not in EXCLUDED_DIRS
        and not d.endswith(".agiparel-sop2-backup")
    )
    relative_base = Path(base).relative_to(ROOT)
    for filename in sorted(filenames):
        relative = relative_base / filename
        if relative.parts and relative.parts[0] == "gemini_export":
            continue
        structure.append(str(relative))

(OUT / "agiparel_structure.txt").write_text(
    "AGIPAREL REPOSITORY STRUCTURE\n"
    "=============================\n"
    + "\n".join(structure)
    + "\n\nGIT STATUS\n==========\n"
    + run_git("status", "--short")
    + "\n\nLATEST COMMIT\n=============\n"
    + run_git("log", "-1", "--oneline")
    + "\n",
    encoding="utf-8"
)

total_source_bytes = sum(len(raw) for _, _, raw in included)
chunk_sizes = [len(c) for c in chunks]

summary = [
    "AGIPAREL GEMINI EXPORT SUMMARY",
    "==============================",
    f"Repository: {ROOT}",
    f"Generated UTC: {datetime.now(timezone.utc).isoformat()}",
    f"Git commit: {run_git('rev-parse', 'HEAD')}",
    f"Included files: {len(included)}",
    f"Excluded files: {len(skipped)}",
    f"Source bytes: {total_source_bytes}",
    f"Chunk count: {len(chunks)}",
    f"Maximum chunk bytes: {MAX_BYTES}",
    f"Largest chunk bytes: {max(chunk_sizes, default=0)}",
    "",
    "All included source files are listed in agiparel_manifest.csv.",
    "All excluded candidate files and reasons are listed in agiparel_exclusions.csv.",
    "SHA-256 hashes permit verification against the current working tree.",
    "Tests are included. Historical backups and dependency/build directories are excluded.",
]
(OUT / "agiparel_summary.txt").write_text(
    "\n".join(summary) + "\n", encoding="utf-8"
)

print("\n========== EXPORT COMPLETE ==========")
print(f"Repository:      {ROOT}")
print(f"Output:          {OUT}")
print(f"Included files:  {len(included)}")
print(f"Excluded files:  {len(skipped)}")
print(f"Source bytes:    {total_source_bytes:,}")
print(f"Chunks:          {len(chunks)}")
print(f"Largest chunk:   {max(chunk_sizes, default=0):,} bytes")
print("\nOutput files:")
for path in sorted(OUT.iterdir()):
    if path.is_file():
        print(f"  {path.name:32} {path.stat().st_size:>12,} bytes")

print("\nReview agiparel_exclusions.csv before uploading.")
PY
