#!/usr/bin/env bash
# ------------------------------------------------------------------------------
# Authoritative version source for ShadowSpray.
#
# The root /VERSION file is the SINGLE source of truth. Every internal module
# derives from it via this script, which PROPAGATES the value to:
#   - internal/version/VERSION   (embedded into the Go binary as the dev default)
#   - frontend/src/version.js    (imported by the React app)
#   - frontend/package.json      (version field)
#
# Usage:
#   scripts/version.sh bump    # increment the revision (3rd segment) and propagate
#   scripts/version.sh sync    # just propagate the current VERSION to the modules
#   scripts/version.sh print   # print the current version
#
# Format: MAJOR.MINOR.REVISION  (REVISION is a monotonically-growing counter)
# ------------------------------------------------------------------------------
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION_FILE="$ROOT/VERSION"

read_version() {
  [ -f "$VERSION_FILE" ] || echo "0.0.0" > "$VERSION_FILE"
  tr -d '[:space:]' < "$VERSION_FILE"
}

bump_revision() {
  local v major minor rev
  v="$(read_version)"
  major="${v%%.*}"
  rev="${v##*.}"
  minor="${v#*.}"; minor="${minor%.*}"
  [[ "$major" =~ ^[0-9]+$ ]] || major=0
  [[ "$minor" =~ ^[0-9]+$ ]] || minor=0
  [[ "$rev"   =~ ^[0-9]+$ ]] || rev=0
  rev=$((rev + 1))
  printf '%s.%s.%s\n' "$major" "$minor" "$rev" > "$VERSION_FILE"
}

propagate() {
  local v; v="$(read_version)"

  # Embedded copy read by the Go binary (internal/version/version.go).
  printf '%s\n' "$v" > "$ROOT/internal/version/VERSION"

  # Frontend version module (imported by the app).
  printf "// GENERATED automatically by scripts/version.sh — do NOT edit by hand.\nexport const APP_VERSION = '%s';\n" "$v" \
    > "$ROOT/frontend/src/version.js"

  # frontend/package.json version field.
  python3 - "$ROOT/frontend/package.json" "$v" <<'PY'
import json, sys
path, ver = sys.argv[1], sys.argv[2]
with open(path, encoding="utf-8") as f:
    data = json.load(f)
data["version"] = ver
with open(path, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY

  echo "$v"
}

cmd="${1:-print}"
case "$cmd" in
  bump)  bump_revision; propagate >/dev/null; echo "ShadowSpray -> $(read_version)";;
  sync)  propagate >/dev/null; echo "ShadowSpray -> $(read_version)";;
  print) read_version;;
  *) echo "usage: $0 {bump|sync|print}" >&2; exit 2;;
esac
