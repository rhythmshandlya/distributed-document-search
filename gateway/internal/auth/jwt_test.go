package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mintRS256Key(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return k
}

func mintToken(t *testing.T, k *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := tok.SignedString(k)
	require.NoError(t, err)
	return signed
}

func TestValidate_ValidToken_ReturnsClaims(t *testing.T) {
	k := mintRS256Key(t)
	v := NewValidator(&k.PublicKey)
	tok := mintToken(t, k, jwt.MapClaims{
		"sub":       "user-123",
		"tenant_id": "acme",
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	c, err := v.Validate(tok)
	require.NoError(t, err)
	assert.Equal(t, "acme", c.TenantID)
	assert.Equal(t, "user-123", c.Subject)
}

func TestValidate_ExpiredToken_Fails(t *testing.T) {
	k := mintRS256Key(t)
	v := NewValidator(&k.PublicKey)
	tok := mintToken(t, k, jwt.MapClaims{
		"sub":       "u",
		"tenant_id": "acme",
		"exp":       time.Now().Add(-time.Hour).Unix(),
	})
	_, err := v.Validate(tok)
	assert.Error(t, err)
}

func TestValidate_MissingTenantID_Fails(t *testing.T) {
	k := mintRS256Key(t)
	v := NewValidator(&k.PublicKey)
	tok := mintToken(t, k, jwt.MapClaims{"sub": "u", "exp": time.Now().Add(time.Hour).Unix()})
	_, err := v.Validate(tok)
	assert.Error(t, err)
}
