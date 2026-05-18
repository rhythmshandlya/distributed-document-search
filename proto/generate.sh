#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
cd "$HERE"

# Requires: protoc, protoc-gen-go, protoc-gen-go-grpc, grpcio-tools (Python)
# Install Go plugins: go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
#                    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

GO_OUT="../gateway/internal/grpcclients/gen"
INDEXER_GO_OUT="../indexer/internal/embedclient/gen"
PY_OUT_EMBED="../ml/embed-service/proto_gen"
PY_OUT_RERANK="../ml/rerank-service/proto_gen"

mkdir -p "$GO_OUT" "$INDEXER_GO_OUT" "$PY_OUT_EMBED" "$PY_OUT_RERANK"

# Go: each proto into its own package directory (paths=import respects the
# `option go_package = ".../v1;…v1"` so files land at gen/embed/v1/ and gen/rerank/v1/).
# This keeps the two generated Go packages (embedv1, rerankv1) in separate directories
# as Go requires (one package per directory).
rm -rf "$GO_OUT/embed" "$GO_OUT/rerank" "$GO_OUT/github.com"
for f in embed.proto rerank.proto; do
  protoc --go_out="$GO_OUT" --go_opt=module=github.com/dss/proto \
         --go-grpc_out="$GO_OUT" --go-grpc_opt=module=github.com/dss/proto \
         "$f"
done

# Indexer needs only the embed stubs (it does not call rerank).
rm -rf "$INDEXER_GO_OUT/embed" "$INDEXER_GO_OUT/github.com"
protoc --go_out="$INDEXER_GO_OUT" --go_opt=module=github.com/dss/proto \
       --go-grpc_out="$INDEXER_GO_OUT" --go-grpc_opt=module=github.com/dss/proto \
       embed.proto

# Python: each ML service only needs its own proto
python -m grpc_tools.protoc -I. \
  --python_out="$PY_OUT_EMBED" --grpc_python_out="$PY_OUT_EMBED" embed.proto

python -m grpc_tools.protoc -I. \
  --python_out="$PY_OUT_RERANK" --grpc_python_out="$PY_OUT_RERANK" rerank.proto

# Touch __init__.py for Python packages
touch "$PY_OUT_EMBED/__init__.py" "$PY_OUT_RERANK/__init__.py"

echo "Generated Go stubs in $GO_OUT"
echo "Generated Python stubs in $PY_OUT_EMBED and $PY_OUT_RERANK"
