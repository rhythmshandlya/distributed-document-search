#!/usr/bin/env bash
set -euo pipefail

OS_URL="${OPENSEARCH_URL:-http://localhost:9200}"
INDEX="${INDEX_NAME:-documents}"

echo "Creating OpenSearch index '$INDEX' at $OS_URL"

curl -fsS -X PUT "$OS_URL/$INDEX" \
  -H "Content-Type: application/json" \
  -d '{
    "settings": {
      "number_of_shards": 3,
      "number_of_replicas": 0,
      "refresh_interval": "1s",
      "analysis": {
        "analyzer": {
          "english_lowercase": {
            "type": "custom",
            "tokenizer": "standard",
            "filter": ["lowercase", "stop", "porter_stem"]
          }
        }
      }
    },
    "mappings": {
      "properties": {
        "tenant_id":    { "type": "keyword" },
        "doc_id":       { "type": "keyword" },
        "chunk_id":     { "type": "keyword" },
        "chunk_offset": { "type": "integer" },
        "title":        { "type": "text", "analyzer": "english_lowercase", "copy_to": "search_all" },
        "body":         { "type": "text", "analyzer": "english_lowercase", "copy_to": "search_all" },
        "search_all":   { "type": "text", "analyzer": "english_lowercase" },
        "metadata":     { "type": "object", "dynamic": false },
        "tags":         { "type": "keyword" },
        "author":       { "type": "keyword" },
        "published_at": { "type": "date" },
        "indexed_at":   { "type": "date" },
        "version":      { "type": "long" }
      }
    }
  }'
echo
echo "Index created."
