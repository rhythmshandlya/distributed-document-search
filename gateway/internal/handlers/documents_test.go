package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dss/gateway/internal/auth"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeProducer struct {
	calls []struct {
		Key string
		Val map[string]any
	}
}

func (f *fakeProducer) Produce(_ context.Context, key string, value any) error {
	b, _ := json.Marshal(value)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	f.calls = append(f.calls, struct {
		Key string
		Val map[string]any
	}{key, m})
	return nil
}

type fakeOSRepo struct{ exists bool }

func (f *fakeOSRepo) Get(_ context.Context, _, _ string) (map[string]any, error) {
	if !f.exists {
		return nil, ErrDocNotFound
	}
	return map[string]any{"doc_id": "x", "tenant_id": "acme", "title": "T", "body": "B"}, nil
}

type fakeCache struct{ tombstoneID string }

func (f *fakeCache) SetTombstone(_ context.Context, _, id string, _ time.Duration) error {
	f.tombstoneID = id
	return nil
}

func withClaims(req *http.Request, tenant string) *http.Request {
	ctx := context.WithValue(req.Context(), auth.ClaimsCtxKey(), &auth.Claims{TenantID: tenant, Subject: "u"})
	return req.WithContext(ctx)
}

func TestPostDocuments_Returns202_AndProduces(t *testing.T) {
	fp := &fakeProducer{}
	h := NewDocumentsHandler(DocumentsDeps{Producer: fp})
	e := echo.New()
	body, _ := json.Marshal(map[string]any{"title": "Hello", "body": "world"})
	req := withClaims(httptest.NewRequest(http.MethodPost, "/api/v1/documents", bytes.NewReader(body)), "acme")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	require.NoError(t, h.Post(c))
	assert.Equal(t, http.StatusAccepted, rec.Code)
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	assert.Equal(t, "acme", resp["tenant_id"])
	assert.NotEmpty(t, resp["doc_id"])
	assert.Len(t, fp.calls, 1)
	assert.Equal(t, "acme", fp.calls[0].Key)
}

func TestGetDocument_NotFound_Returns404(t *testing.T) {
	repo := &fakeOSRepo{}
	h := NewDocumentsHandler(DocumentsDeps{OSRepo: repo})
	e := echo.New()
	req := withClaims(httptest.NewRequest(http.MethodGet, "/api/v1/documents/x", nil), "acme")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("x")
	require.NoError(t, h.Get(c))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestDeleteDocument_ProducesTombstoneAndQueuesDelete(t *testing.T) {
	repo := &fakeOSRepo{exists: true}
	cache := &fakeCache{}
	fp := &fakeProducer{}
	h := NewDocumentsHandler(DocumentsDeps{OSRepo: repo, Producer: fp, Cache: cache})
	e := echo.New()
	req := withClaims(httptest.NewRequest(http.MethodDelete, "/api/v1/documents/x", nil), "acme")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("x")
	require.NoError(t, h.Delete(c))
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, "x", cache.tombstoneID)
	assert.Len(t, fp.calls, 1)
}
