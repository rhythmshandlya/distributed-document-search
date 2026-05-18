import grpc
import logging
from concurrent import futures

from src.config import Config
from src.model import RerankModel
from proto_gen import rerank_pb2, rerank_pb2_grpc

logger = logging.getLogger(__name__)


class RerankServicer(rerank_pb2_grpc.RerankerServicer):
    def __init__(self, model: RerankModel):
        self.model = model

    def Health(self, request, context):
        return rerank_pb2.HealthResponse(status="ok", model_version=self.model.version)

    def Rerank(self, request, context):
        pairs = [(request.query, c.text) for c in request.candidates]
        scores = self.model.score_batch(pairs)
        scored = [
            rerank_pb2.ScoredCandidate(doc_id=c.doc_id, score=s)
            for c, s in zip(request.candidates, scores)
        ]
        return rerank_pb2.RerankResponse(scored=scored, model_version=self.model.version)


def _make_server(port: int = 0):
    cfg = Config()
    model = RerankModel(cfg.model_name)
    # Warm the cross-encoder so the first user-facing call doesn't pay the
    # PyTorch JIT / kernel-cache cost. Use a realistic-length passage so the
    # attention tensors get sized like real traffic and the kernels for that
    # shape are compiled+cached; otherwise the first real call still pays JIT.
    _warmup_q = "what are the long-term cardiovascular effects of diet"
    _warmup_p = (
        "Recent meta-analyses of randomised controlled trials have examined the "
        "long-term cardiovascular effects of various dietary patterns. The "
        "Mediterranean diet, characterised by high intake of olive oil, nuts, "
        "vegetables and fish, was associated with a relative risk reduction of "
        "29% for major cardiovascular events over a five-year follow-up period. "
    ) * 4  # ~120 tokens, close to real document chunks
    _ = model.score_batch([(_warmup_q, _warmup_p)] * 20)
    logger.info("rerank-service warmup complete")
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=8),
        options=[("grpc.max_receive_message_length", 32 * 1024 * 1024)],
    )
    rerank_pb2_grpc.add_RerankerServicer_to_server(RerankServicer(model), server)
    bound = server.add_insecure_port(f"[::]:{port}")
    return server, bound


def serve_in_thread():
    s, p = _make_server(0)
    s.start()
    return s, p


def serve():
    logging.basicConfig(level=Config().log_level)
    s, p = _make_server(Config().grpc_port)
    s.start()
    logger.info("rerank-service listening on :%d", p)
    s.wait_for_termination()


if __name__ == "__main__":
    serve()
