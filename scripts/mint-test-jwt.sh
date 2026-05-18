#!/usr/bin/env bash
# Usage: ./mint-test-jwt.sh <tenant_id> [subject]
# Prints a single-line JWT (RS256) to stdout. Valid 1 hour.
set -euo pipefail
TENANT="${1:?usage: mint-test-jwt.sh <tenant_id> [subject]}"
SUB="${2:-test-user}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
KEY="$HERE/.keys/jwt-test.pem"
[ -f "$KEY" ] || { echo "Run scripts/gen-rsa-key.sh first" >&2; exit 1; }

NOW=$(date +%s)
EXP=$((NOW + 3600))

# Base64URL encoding (no padding, +/ -> -_)
b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }

HEADER=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
PAYLOAD=$(printf '{"sub":"%s","tenant_id":"%s","iat":%d,"exp":%d}' "$SUB" "$TENANT" "$NOW" "$EXP" | b64url)
SIG=$(printf '%s' "$HEADER.$PAYLOAD" | openssl dgst -sha256 -sign "$KEY" -binary | b64url)
printf '%s.%s.%s\n' "$HEADER" "$PAYLOAD" "$SIG"
