#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
cd "$HERE"

# Requires: protoc, protoc-gen-go, protoc-gen-go-grpc, grpcio-tools (Python)
# Install Go plugins: go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
#                    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

GO_OUT="../gateway/internal/grpcclients/gen"
PY_OUT_EMBED="../ml/embed-service/proto_gen"
PY_OUT_RERANK="../ml/rerank-service/proto_gen"

mkdir -p "$GO_OUT" "$PY_OUT_EMBED" "$PY_OUT_RERANK"

# Go: both protos generated into one tree, the gateway uses both
for f in embed.proto rerank.proto; do
  protoc --go_out="$GO_OUT" --go_opt=paths=source_relative \
         --go-grpc_out="$GO_OUT" --go-grpc_opt=paths=source_relative \
         "$f"
done

# Python: each ML service only needs its own proto
python -m grpc_tools.protoc -I. \
  --python_out="$PY_OUT_EMBED" --grpc_python_out="$PY_OUT_EMBED" embed.proto

python -m grpc_tools.protoc -I. \
  --python_out="$PY_OUT_RERANK" --grpc_python_out="$PY_OUT_RERANK" rerank.proto

# Touch __init__.py for Python packages
touch "$PY_OUT_EMBED/__init__.py" "$PY_OUT_RERANK/__init__.py"

echo "Generated Go stubs in $GO_OUT"
echo "Generated Python stubs in $PY_OUT_EMBED and $PY_OUT_RERANK"
