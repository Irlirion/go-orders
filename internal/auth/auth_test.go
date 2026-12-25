package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestTokens(t *testing.T) {
	const users = `{"alice":"test-password"}`
	_, err := New("short", users)
	require.Error(t, err)
	tokens, err := New("", users)
	require.NoError(t, err)
	_, err = tokens.Login("alice", "wrong")
	require.ErrorIs(t, err, ErrCredentials)
	raw, err := tokens.Login("alice", "test-password")
	require.NoError(t, err)
	user, err := tokens.Verify(raw)
	require.NoError(t, err)
	require.Equal(t, "alice", user)
	other, err := New("", users)
	require.NoError(t, err)
	_, err = other.Verify(raw)
	require.ErrorIs(t, err, ErrCredentials)
	for _, tc := range []struct {
		name     string
		method   jwt.SigningMethod
		audience string
		expiry   *jwt.NumericDate
	}{
		{"expired", jwt.SigningMethodHS256, audience, jwt.NewNumericDate(time.Now().Add(-time.Hour))},
		{"no expiration", jwt.SigningMethodHS256, audience, nil},
		{"wrong algorithm", jwt.SigningMethodHS512, audience, jwt.NewNumericDate(time.Now().Add(time.Hour))},
		{"wrong audience", jwt.SigningMethodHS256, "other", jwt.NewNumericDate(time.Now().Add(time.Hour))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := jwt.RegisteredClaims{Issuer: issuer, Subject: "alice", Audience: jwt.ClaimStrings{tc.audience}, ExpiresAt: tc.expiry}
			raw, err := jwt.NewWithClaims(tc.method, claims).SignedString(tokens.key)
			require.NoError(t, err)
			_, err = tokens.Verify(raw)
			require.ErrorIs(t, err, ErrCredentials)
		})
	}
}
