FROM python:3.11-slim AS base
WORKDIR /app

# System deps for sentence-transformers / torch
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential curl && rm -rf /var/lib/apt/lists/*

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

# Pre-download model to bake into image (avoids cold start at runtime)
RUN python -c "from sentence_transformers import SentenceTransformer; SentenceTransformer('BAAI/bge-small-en-v1.5')"

COPY src/ ./src/
COPY proto_gen/ ./proto_gen/

ENV PYTHONUNBUFFERED=1
ENV PYTHONPATH=/app:/app/proto_gen

EXPOSE 50051
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=3 \
  CMD python -c "import grpc; from proto_gen import embed_pb2, embed_pb2_grpc; \
        ch=grpc.insecure_channel('localhost:50051'); \
        stub=embed_pb2_grpc.EmbedderStub(ch); \
        r=stub.Health(embed_pb2.HealthRequest(), timeout=2); \
        exit(0 if r.status=='ok' else 1)"

CMD ["python", "-m", "src.server"]
