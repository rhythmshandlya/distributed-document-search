"""Root conftest — add proto_gen/ to sys.path so generated stubs' bare imports resolve.

The generated `rerank_pb2_grpc.py` does `import rerank_pb2 as rerank__pb2` (bare, not relative),
so the proto_gen directory itself must be on sys.path in addition to the project root.
"""
import os
import sys

ROOT = os.path.dirname(os.path.abspath(__file__))
PROTO_GEN = os.path.join(ROOT, "proto_gen")
for p in (ROOT, PROTO_GEN):
    if p not in sys.path:
        sys.path.insert(0, p)
