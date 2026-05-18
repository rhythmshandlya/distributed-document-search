#!/usr/bin/env bash
set -euo pipefail

# Prevent MSYS/Git-Bash on Windows from mangling /opt/... paths passed to docker exec
export MSYS_NO_PATHCONV=1

BROKER="${KAFKA_BROKER:-localhost:9092}"
CONTAINER="${KAFKA_CONTAINER:-dss-kafka}"

create_topic() {
  local name="$1" partitions="$2"
  docker exec "$CONTAINER" \
    /opt/kafka/bin/kafka-topics.sh \
    --bootstrap-server "$BROKER" \
    --create --if-not-exists \
    --topic "$name" \
    --partitions "$partitions" \
    --replication-factor 1 \
    --config retention.ms=604800000 \
    --config cleanup.policy=delete
  echo "Topic '$name' ready."
}

create_topic doc.upsert 24
create_topic doc.delete 24
create_topic doc.indexed 8
