FROM python:3.11-slim AS base
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends build-essential curl && rm -rf /var/lib/apt/lists/*

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

RUN python -c "from sentence_transformers import CrossEncoder; CrossEncoder('cross-encoder/ms-marco-MiniLM-L-6-v2')"

COPY src/ ./src/
COPY proto_gen/ ./proto_gen/

ENV PYTHONUNBUFFERED=1
ENV PYTHONPATH=/app:/app/proto_gen
EXPOSE 50052
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=3 \
  CMD python -c "import grpc; from proto_gen import rerank_pb2, rerank_pb2_grpc; \
        ch=grpc.insecure_channel('localhost:50052'); \
        stub=rerank_pb2_grpc.RerankerStub(ch); \
        r=stub.Health(rerank_pb2.HealthRequest(), timeout=2); \
        exit(0 if r.status=='ok' else 1)"

CMD ["python", "-m", "src.server"]
