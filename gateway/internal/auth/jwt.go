package auth

import (
	"crypto/rsa"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	Subject  string
	TenantID string
	Roles    []string
}

type Validator struct {
	pub *rsa.PublicKey
}

func NewValidator(pub *rsa.PublicKey) *Validator { return &Validator{pub: pub} }

func (v *Validator) Validate(raw string) (*Claims, error) {
	tok, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return v.pub, nil
	})
	if err != nil {
		return nil, err
	}
	if !tok.Valid {
		return nil, errors.New("token invalid")
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("unexpected claims type")
	}
	tenant, _ := claims["tenant_id"].(string)
	if tenant == "" {
		return nil, errors.New("token missing tenant_id claim")
	}
	sub, _ := claims["sub"].(string)
	c := &Claims{Subject: sub, TenantID: tenant}
	if r, ok := claims["roles"].([]any); ok {
		for _, role := range r {
			if rs, ok := role.(string); ok {
				c.Roles = append(c.Roles, rs)
			}
		}
	}
	return c, nil
}
