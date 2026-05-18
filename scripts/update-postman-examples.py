#!/usr/bin/env python3
"""Replace every placeholder example in postman/collection.json with real captures.

For each endpoint we hit the running gateway across all interesting status codes
(200/202/400/401/404) and capture status + headers + body. This script:

  1. wipes every auto-generated example (the `<string>` / `<uri>` placeholders),
  2. injects one real captured example per (endpoint, status_code) pair,
  3. ensures Postman picks the right colour by using integer status codes and
     standard reason phrases.

Input: /tmp/postman-captures/{h,b}-<name>-<code>.{txt,json}
Output: postman/collection.json (rewritten in place)
"""
import json
import re
import tempfile
import uuid
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
_CAND = [Path("/tmp/postman-captures"), Path(tempfile.gettempdir()) / "postman-captures"]
CAPTURE_DIR = next((p for p in _CAND if p.exists()), _CAND[0])
COLLECTION = REPO / "postman" / "collection.json"

# Standard HTTP reason phrases — Postman uses these for colour coding (green/yellow/red).
STATUS_TEXT = {
    200: "OK",
    202: "Accepted",
    400: "Bad Request",
    401: "Unauthorized",
    403: "Forbidden",
    404: "Not Found",
    422: "Unprocessable Entity",
    429: "Too Many Requests",
    503: "Service Unavailable",
}

# Human-readable name for each captured example, by status code.
EXAMPLE_NAMES = {
    "healthz": {
        200: "Process is alive",
    },
    "readyz": {
        200: "All dependencies reachable",
    },
    "doc-post": {
        202: "Document accepted for asynchronous indexing",
        400: "Malformed request body (missing required field)",
        401: "Missing or invalid bearer token",
    },
    "doc-get": {
        200: "Document found",
        401: "Missing or invalid bearer token",
        404: "Document not found (or soft-deleted)",
    },
    "doc-del": {
        202: "Delete accepted, tombstone written",
        401: "Missing or invalid bearer token",
    },
    "search": {
        200: "Hybrid search results",
        400: "Missing required query parameter `q`",
        401: "Missing or invalid bearer token",
    },
}

# Map capture-file base → Postman request name.
ENDPOINT_TO_REQUEST = {
    "healthz": "Liveness probe",
    "readyz":  "Readiness probe (three-state)",
    "doc-post": "Index or upsert a document (async)",
    "doc-get":  "Retrieve a single document",
    "doc-del":  "Delete a document (async, tombstone-backed)",
    "search":   "Hybrid search",
}


def parse_headers(path):
    """Returns (status_code, status_text, [(key, value), ...]) from a curl -D dump."""
    raw = path.read_text(encoding="utf-8", errors="replace")
    lines = [ln.rstrip("\r\n") for ln in raw.splitlines() if ln.strip()]
    if not lines:
        return 200, "OK", []
    status_line = lines[0]
    m = re.match(r"HTTP/[\d.]+\s+(\d+)\s*(.*)", status_line)
    code = int(m.group(1)) if m else 200
    text = STATUS_TEXT.get(code, (m.group(2).strip() if m else "OK") or "OK")
    headers = []
    drop = {"transfer-encoding", "content-length", "date", "x-request-id"}
    for ln in lines[1:]:
        if ":" in ln:
            k, _, v = ln.partition(":")
            if k.strip().lower() not in drop:
                headers.append((k.strip(), v.strip()))
    return code, text, headers


def find_request(items, name):
    for it in items:
        if it.get("name") == name and "request" in it:
            return it
        if "item" in it:
            r = find_request(it["item"], name)
            if r:
                return r
    return None


def pretty_json(s):
    try:
        return json.dumps(json.loads(s), indent=2)
    except Exception:
        return s


def main():
    spec = json.loads(COLLECTION.read_text(encoding="utf-8"))

    # Group capture files by endpoint base.
    by_endpoint = {}
    for body_file in sorted(CAPTURE_DIR.glob("b-*.json")):
        # b-doc-post-202.json -> ("doc-post", 202)
        stem = body_file.stem[2:]  # strip "b-"
        m = re.match(r"^(.+)-(\d{3})$", stem)
        if not m:
            continue
        base, code = m.group(1), int(m.group(2))
        hdr_file = CAPTURE_DIR / f"h-{base}-{code}.txt"
        if not hdr_file.exists():
            continue
        by_endpoint.setdefault(base, []).append((code, hdr_file, body_file))

    for base, captures in by_endpoint.items():
        req_name = ENDPOINT_TO_REQUEST.get(base)
        if not req_name:
            print(f"  SKIP unknown endpoint base: {base}")
            continue
        item = find_request(spec["item"], req_name)
        if item is None:
            print(f"  NOT FOUND: {req_name}")
            continue

        # Wipe ALL existing examples — placeholder noise included.
        new_examples = []
        captures.sort()  # sort by status code so 2xx comes first → default example in Postman
        for code, hdr_file, body_file in captures:
            status_code, status_text, headers = parse_headers(hdr_file)
            body = pretty_json(body_file.read_text(encoding="utf-8"))
            example_name = EXAMPLE_NAMES.get(base, {}).get(code, status_text)
            ex = {
                "id": str(uuid.uuid4()),
                "name": f"{code} — {example_name}",
                "originalRequest": item["request"],
                "header": [{"key": k, "value": v} for k, v in headers],
                "code": status_code,  # integer — required for Postman colour
                "status": status_text,
                "_postman_previewlanguage": "json",
                "body": body,
            }
            new_examples.append(ex)
        item["response"] = new_examples
        statuses = " · ".join(f"{c}" for c, _, _ in captures)
        print(f"  OK  {req_name:<48} examples: {statuses}")

    COLLECTION.write_text(json.dumps(spec, indent=2) + "\n", encoding="utf-8")
    print(f"\nrewrote {COLLECTION}")


if __name__ == "__main__":
    main()
