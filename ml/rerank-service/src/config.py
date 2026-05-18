import os
from dataclasses import dataclass

@dataclass(frozen=True)
class Config:
    model_name: str = os.environ.get("RERANK_MODEL", "cross-encoder/ms-marco-MiniLM-L-6-v2")
    grpc_port: int = int(os.environ.get("GRPC_PORT", "50052"))
    max_batch: int = int(os.environ.get("MAX_BATCH", "64"))
    log_level: str = os.environ.get("LOG_LEVEL", "INFO")
