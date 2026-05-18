#!/usr/bin/env bash
set -euo pipefail

# Prevent MSYS/Git-Bash on Windows from mangling /opt/... paths passed to docker exec
export MSYS_NO_PATHCONV=1

HERE="$(cd "$(dirname "$0")" && pwd)"

echo "==> Waiting for OpenSearch..."
until curl -fsS http://localhost:9200/_cluster/health > /dev/null 2>&1; do sleep 2; done
echo "==> Waiting for Qdrant..."
until curl -fsS http://localhost:6333/readyz > /dev/null 2>&1; do sleep 2; done
echo "==> Waiting for Kafka..."
until docker exec dss-kafka /opt/kafka/bin/kafka-broker-api-versions.sh --bootstrap-server localhost:9092 > /dev/null 2>&1; do sleep 2; done

bash "$HERE/opensearch-index.sh"
bash "$HERE/qdrant-collection.sh"
bash "$HERE/kafka-topics.sh"

echo "==> All bootstrap done."
