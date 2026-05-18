import grpc
import pytest
from src.server import serve_in_thread
from proto_gen import embed_pb2, embed_pb2_grpc

@pytest.fixture(scope="module")
def channel():
    server, port = serve_in_thread()
    ch = grpc.insecure_channel(f"localhost:{port}")
    yield ch
    server.stop(grace=0)

def test_health_returns_ok(channel):
    stub = embed_pb2_grpc.EmbedderStub(channel)
    resp = stub.Health(embed_pb2.HealthRequest())
    assert resp.status == "ok"
    assert "bge-small" in resp.model_version.lower()

def test_embed_returns_384_floats(channel):
    stub = embed_pb2_grpc.EmbedderStub(channel)
    resp = stub.Embed(embed_pb2.EmbedRequest(text="hello world"))
    assert len(resp.vector) == 384

def test_embed_batch(channel):
    stub = embed_pb2_grpc.EmbedderStub(channel)
    resp = stub.EmbedBatch(embed_pb2.EmbedBatchRequest(texts=["a", "b", "c"]))
    assert len(resp.vectors) == 3
    assert all(len(v.values) == 384 for v in resp.vectors)
