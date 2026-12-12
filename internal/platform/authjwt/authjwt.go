// Package authjwt issues and verifies EdDSA (Ed25519) access tokens.
// user-svc holds the private key; the gateway verifies locally with the
// public key, so no per-request call to user-svc is needed.
package authjwt

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "paylens-user-svc"

// Verification failure reasons; used as a bounded metric label.
const (
	ReasonMissing = "missing"
	ReasonExpired = "expired"
	ReasonInvalid = "invalid"
)

// VerifyError reports why a token was rejected.
type VerifyError struct {
	Reason string
	Err    error
}

func (e *VerifyError) Error() string {
	if e.Err == nil {
		return "jwt " + e.Reason
	}
	return "jwt " + e.Reason + ": " + e.Err.Error()
}

func (e *VerifyError) Unwrap() error { return e.Err }

// Issuer signs access tokens.
type Issuer struct {
	key ed25519.PrivateKey
	ttl time.Duration
	now func() time.Time
}

// NewIssuer parses a PEM Ed25519 private key.
func NewIssuer(privatePEM []byte, ttl time.Duration) (*Issuer, error) {
	k, err := jwt.ParseEdPrivateKeyFromPEM(privatePEM)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not ed25519")
	}
	return &Issuer{key: key, ttl: ttl, now: time.Now}, nil
}

// Issue returns a token for userID and its expiry.
func (i *Issuer) Issue(userID string) (string, time.Time, error) {
	now := i.now()
	exp := now.Add(i.ttl)
	claims := jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(i.key)
	return tok, exp, err
}

// Verifier checks access tokens.
type Verifier struct {
	key ed25519.PublicKey
}

// NewVerifier parses a PEM Ed25519 public key.
func NewVerifier(publicPEM []byte) (*Verifier, error) {
	k, err := jwt.ParseEdPublicKeyFromPEM(publicPEM)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}
	key, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("public key is not ed25519")
	}
	return &Verifier{key: key}, nil
}

// Verify returns the user id (subject) or a *VerifyError.
func (v *Verifier) Verify(token string) (string, error) {
	if token == "" {
		return "", &VerifyError{Reason: ReasonMissing}
	}
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return v.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
	)
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return "", &VerifyError{Reason: ReasonExpired, Err: err}
	case err != nil:
		return "", &VerifyError{Reason: ReasonInvalid, Err: err}
	case claims.Subject == "":
		return "", &VerifyError{Reason: ReasonInvalid, Err: errors.New("empty subject")}
	}
	return claims.Subject, nil
}

// GenerateKeyPair returns a PEM-encoded Ed25519 pair (PKCS#8 private, PKIX public).
func GenerateKeyPair() (privatePEM, publicPEM []byte, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), nil
}
