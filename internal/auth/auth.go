// Package auth issues short-lived access tokens for configured demo accounts.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "orders-gateway"
const audience = "cart"
const Lifetime = 15 * time.Minute

var ErrCredentials = errors.New("invalid credentials")

type Tokens struct {
	key   []byte
	users map[string]string
}

func New(secret, accounts string) (*Tokens, error) {
	t := &Tokens{key: []byte(secret)}
	if secret == "" {
		t.key = make([]byte, 32)
		if _, err := rand.Read(t.key); err != nil {
			return nil, err
		}
	}
	if len(t.key) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes")
	}
	if err := json.Unmarshal([]byte(accounts), &t.users); err != nil || len(t.users) == 0 {
		return nil, errors.New("DEMO_USERS must be a non-empty JSON object")
	}
	for user, password := range t.users {
		if user == "" || password == "" {
			return nil, errors.New("empty demo credentials")
		}
	}
	return t, nil
}

func (t *Tokens) Login(user, password string) (string, error) {
	expected, ok := t.users[user]
	if !ok || subtle.ConstantTimeCompare([]byte(password), []byte(expected)) != 1 {
		return "", ErrCredentials
	}
	now := time.Now()
	claims := jwt.RegisteredClaims{Issuer: issuer, Subject: user, Audience: jwt.ClaimStrings{audience}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(Lifetime))}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.key)
}

func (t *Tokens) Verify(raw string) (string, error) {
	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return t.key, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithAudience(audience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid || claims.Subject == "" {
		return "", ErrCredentials
	}
	return claims.Subject, nil
}
