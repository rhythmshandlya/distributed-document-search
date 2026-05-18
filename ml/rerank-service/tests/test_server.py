import grpc
import pytest
from src.server import serve_in_thread
from proto_gen import rerank_pb2, rerank_pb2_grpc

@pytest.fixture(scope="module")
def channel():
    server, port = serve_in_thread()
    ch = grpc.insecure_channel(f"localhost:{port}")
    yield ch
    server.stop(grace=0)

def test_health(channel):
    stub = rerank_pb2_grpc.RerankerStub(channel)
    r = stub.Health(rerank_pb2.HealthRequest())
    assert r.status == "ok"

def test_rerank_orders_relevant_first(channel):
    stub = rerank_pb2_grpc.RerankerStub(channel)
    req = rerank_pb2.RerankRequest(
        query="kubernetes networking",
        candidates=[
            rerank_pb2.Candidate(doc_id="a", text="The capital of France is Paris."),
            rerank_pb2.Candidate(doc_id="b", text="Kubernetes networking uses CNI plugins."),
            rerank_pb2.Candidate(doc_id="c", text="Bananas are a popular fruit."),
        ],
    )
    resp = stub.Rerank(req)
    assert len(resp.scored) == 3
    top = max(resp.scored, key=lambda s: s.score)
    assert top.doc_id == "b"
