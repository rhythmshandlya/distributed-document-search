from sentence_transformers import CrossEncoder

class RerankModel:
    def __init__(self, model_name: str):
        self.model_name = model_name
        self.model = CrossEncoder(model_name, device="cpu", max_length=512)

    def score(self, query: str, passage: str) -> float:
        return float(self.model.predict([(query, passage)])[0])

    def score_batch(self, pairs: list[tuple[str, str]]) -> list[float]:
        if not pairs:
            return []
        scores = self.model.predict(list(pairs), show_progress_bar=False)
        return [float(s) for s in scores]

    @property
    def version(self) -> str:
        return self.model_name
