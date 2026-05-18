import os
import sys
# Generated stubs in proto_gen/ use bare `import embed_pb2` — add that dir to sys.path
_PROTO_GEN = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "proto_gen")
if _PROTO_GEN not in sys.path:
    sys.path.insert(0, _PROTO_GEN)

import grpc
import logging
from concurrent import futures

from src.config import Config
from src.model import EmbedModel
from proto_gen import embed_pb2, embed_pb2_grpc

logger = logging.getLogger(__name__)


class EmbedServicer(embed_pb2_grpc.EmbedderServicer):
    def __init__(self, model: EmbedModel):
        self.model = model

    def Health(self, request, context):
        return embed_pb2.HealthResponse(status="ok", model_version=self.model.version)

    def Embed(self, request, context):
        vec = self.model.embed(request.text)
        return embed_pb2.EmbedResponse(vector=vec.tolist(), model_version=self.model.version)

    def EmbedBatch(self, request, context):
        vecs = self.model.embed_batch(list(request.texts))
        return embed_pb2.EmbedBatchResponse(
            vectors=[embed_pb2.Vector(values=v.tolist()) for v in vecs],
            model_version=self.model.version,
        )


def _make_server(port: int = 0):
    cfg = Config()
    model = EmbedModel(cfg.model_name)
    # Warm the bi-encoder so the first user call doesn't pay JIT/cold cost.
    _ = model.embed("warmup")
    logger.info("embed-service warmup complete")
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=8),
        options=[
            ("grpc.max_send_message_length", 32 * 1024 * 1024),
            ("grpc.max_receive_message_length", 32 * 1024 * 1024),
        ],
    )
    embed_pb2_grpc.add_EmbedderServicer_to_server(EmbedServicer(model), server)
    bound = server.add_insecure_port(f"[::]:{port}")
    return server, bound


def serve_in_thread():
    server, port = _make_server(0)
    server.start()
    return server, port


def serve():
    logging.basicConfig(level=Config().log_level)
    server, port = _make_server(Config().grpc_port)
    server.start()
    logger.info("embed-service listening on :%d", port)
    server.wait_for_termination()


if __name__ == "__main__":
    serve()
