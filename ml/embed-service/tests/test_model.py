import numpy as np
import pytest
from src.model import EmbedModel

@pytest.fixture(scope="module")
def model():
    return EmbedModel("BAAI/bge-small-en-v1.5")

def test_embed_returns_384_dim_vector(model):
    vec = model.embed("hello world")
    assert isinstance(vec, np.ndarray)
    assert vec.shape == (384,)
    assert vec.dtype == np.float32

def test_embed_is_unit_normalized(model):
    vec = model.embed("hello world")
    assert abs(np.linalg.norm(vec) - 1.0) < 1e-4

def test_similar_texts_have_high_cosine_similarity(model):
    v1 = model.embed("dogs are loyal pets")
    v2 = model.embed("canines are faithful animals")
    v3 = model.embed("the stock market crashed yesterday")
    sim_related = float(np.dot(v1, v2))
    sim_unrelated = float(np.dot(v1, v3))
    assert sim_related > sim_unrelated + 0.1

def test_embed_batch_returns_n_vectors(model):
    texts = ["one", "two", "three", "four"]
    vecs = model.embed_batch(texts)
    assert vecs.shape == (4, 384)
