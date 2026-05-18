import numpy as np
from sentence_transformers import SentenceTransformer

class EmbedModel:
    def __init__(self, model_name: str):
        self.model_name = model_name
        # BGE-small is symmetric — no query/passage prefix needed
        self.model = SentenceTransformer(model_name, device="cpu")

    def embed(self, text: str) -> np.ndarray:
        return self._embed_batch([text])[0]

    def embed_batch(self, texts: list[str]) -> np.ndarray:
        return self._embed_batch(texts)

    def _embed_batch(self, texts: list[str]) -> np.ndarray:
        vecs = self.model.encode(
            texts,
            normalize_embeddings=True,
            convert_to_numpy=True,
            show_progress_bar=False,
        )
        return vecs.astype(np.float32)

    @property
    def version(self) -> str:
        return self.model_name
