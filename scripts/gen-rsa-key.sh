#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$HERE/.keys"
openssl genrsa -out "$HERE/.keys/jwt-test.pem" 2048 2>/dev/null
openssl rsa -in "$HERE/.keys/jwt-test.pem" -pubout -out "$HERE/.keys/jwt-test.pub" 2>/dev/null
echo "Wrote $HERE/.keys/jwt-test.pem (private) and $HERE/.keys/jwt-test.pub (public)"
