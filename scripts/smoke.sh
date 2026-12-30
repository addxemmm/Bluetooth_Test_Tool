#!/usr/bin/env bash
# API smoke test against a running Bluetooth Test Tool instance.
# Usage: scripts/smoke.sh [base-url]   (default http://127.0.0.1:18081)
# Requires: curl, python3. Does not trigger RF scans, captures or active tests.
set -euo pipefail

BASE="${1:-http://127.0.0.1:18081}"
BASE="${BASE%/}"
AUTH_ARGS=()
if [ -n "${BT_API_TOKEN:-}" ]; then
  AUTH_ARGS=(-H "Authorization: Bearer ${BT_API_TOKEN}")
fi

fail() { echo "[FAIL] $*" >&2; exit 1; }
pass() { echo "[PASS] $*"; }

command -v curl >/dev/null 2>&1 || fail "curl is required"
command -v python3 >/dev/null 2>&1 || fail "python3 is required"

TMP="$(mktemp -d)"
cleanup() { rm -rf "$TMP"; }
trap cleanup EXIT

echo "[*] health"
HEALTH="$(curl -fsS -m 5 "$BASE/api/v1/health")" || fail "GET $BASE/api/v1/health failed"
printf '%s' "$HEALTH" | python3 -c '
import json, sys
data = json.load(sys.stdin)
if data.get("status") != "ok":
    raise SystemExit("health status = %r" % data.get("status"))
' || fail "health response is not ok: $HEALTH"
echo "    $HEALTH"
pass "GET /api/v1/health"

check_json_endpoint() {
  local label="$1" path="$2"
  local body="$TMP/body.json" code
  code="$(curl -sS -m 10 "${AUTH_ARGS[@]}" -o "$body" -w '%{http_code}' "$BASE$path")" \
    || fail "GET $path failed"
  [ "$code" = "200" ] || fail "GET $path returned HTTP $code"
  python3 - "$body" <<'PY' || fail "GET $path did not return valid JSON"
import json, sys
with open(sys.argv[1], encoding="utf-8") as fh:
    json.load(fh)
PY
  pass "$label"
}

echo "[*] read-only API endpoints"
check_json_endpoint "GET /api/v1/system" "/api/v1/system"
check_json_endpoint "GET /api/v1/adapters" "/api/v1/adapters"
check_json_endpoint "GET /api/v1/scan/latest" "/api/v1/scan/latest"
check_json_endpoint "GET /api/v1/jobs" "/api/v1/jobs"
check_json_endpoint "GET /api/v1/runs" "/api/v1/runs"
check_json_endpoint "GET /api/v1/fixture" "/api/v1/fixture"
check_json_endpoint "GET /api/v1/sniffer" "/api/v1/sniffer"
check_json_endpoint "GET /api/v1/sniffer/captures" "/api/v1/sniffer/captures"

echo "[*] frontend"
INDEX="$TMP/index.html"
curl -fsS -m 10 "$BASE/" -o "$INDEX" || fail "GET $BASE/ failed"
if grep -Eqi 'Bluetooth Test Tool|id="app"' "$INDEX"; then
  pass "GET / (frontend index)"
else
  fail "frontend index does not contain 'Bluetooth Test Tool' or id=\"app\""
fi

echo "[ok] smoke test passed"
