import os
from dataclasses import dataclass

@dataclass(frozen=True)
class Config:
    model_name: str = os.environ.get("EMBED_MODEL", "BAAI/bge-small-en-v1.5")
    grpc_port: int = int(os.environ.get("GRPC_PORT", "50051"))
    max_batch: int = int(os.environ.get("MAX_BATCH", "32"))
    log_level: str = os.environ.get("LOG_LEVEL", "INFO")
