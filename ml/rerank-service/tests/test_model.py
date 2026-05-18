import pytest
from src.model import RerankModel

@pytest.fixture(scope="module")
def model():
    return RerankModel("cross-encoder/ms-marco-MiniLM-L-6-v2")

def test_score_pair_returns_float(model):
    score = model.score("what is kubernetes", "Kubernetes is a container orchestrator")
    assert isinstance(score, float)

def test_relevant_pair_scores_higher_than_irrelevant(model):
    query = "what is kubernetes"
    relevant = "Kubernetes is an open-source container orchestration platform"
    irrelevant = "Bananas are yellow when ripe"
    s_rel = model.score(query, relevant)
    s_irr = model.score(query, irrelevant)
    assert s_rel > s_irr

def test_rerank_batch_preserves_count(model):
    pairs = [("query", f"doc {i}") for i in range(10)]
    scores = model.score_batch(pairs)
    assert len(scores) == 10
