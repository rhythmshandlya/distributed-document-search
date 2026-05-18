#!/usr/bin/env bash
set -euo pipefail

QD_URL="${QDRANT_URL:-http://localhost:6333}"
COLLECTION="${COLLECTION_NAME:-documents}"

echo "Creating Qdrant collection '$COLLECTION' at $QD_URL"

curl -fsS -X PUT "$QD_URL/collections/$COLLECTION" \
  -H "Content-Type: application/json" \
  -d '{
    "vectors": {
      "size": 384,
      "distance": "Cosine"
    },
    "hnsw_config": {
      "m": 16,
      "ef_construct": 200,
      "full_scan_threshold": 10000
    },
    "optimizers_config": {
      "default_segment_number": 2,
      "indexing_threshold": 20000
    }
  }'
echo

# Tenant-optimized payload index (Qdrant 1.16+)
curl -fsS -X PUT "$QD_URL/collections/$COLLECTION/index" \
  -H "Content-Type: application/json" \
  -d '{
    "field_name": "tenant_id",
    "field_schema": { "type": "keyword", "is_tenant": true }
  }'
echo

curl -fsS -X PUT "$QD_URL/collections/$COLLECTION/index" \
  -H "Content-Type: application/json" \
  -d '{ "field_name": "doc_id", "field_schema": "keyword" }'
echo
echo "Collection created with tenant payload index."
