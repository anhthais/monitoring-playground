package authjwt

import (
	"errors"
	"testing"
	"time"
)

func newPair(t *testing.T) (*Issuer, *Verifier) {
	t.Helper()
	priv, pub, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	iss, err := NewIssuer(priv, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ver, err := NewVerifier(pub)
	if err != nil {
		t.Fatal(err)
	}
	return iss, ver
}

func reasonOf(err error) string {
	var ve *VerifyError
	if errors.As(err, &ve) {
		return ve.Reason
	}
	return ""
}

func TestIssueAndVerify(t *testing.T) {
	iss, ver := newPair(t)
	tok, exp, err := iss.Issue("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 14*time.Minute {
		t.Fatalf("expiry too soon: %v", exp)
	}
	got, err := ver.Verify(tok)
	if err != nil || got != "user-1" {
		t.Fatalf("Verify = %q, %v", got, err)
	}
}

func TestVerifyRejects(t *testing.T) {
	iss, ver := newPair(t)
	expiredIss, _ := newPair(t)
	expiredIss.key = iss.key
	expiredIss.now = func() time.Time { return time.Now().Add(-time.Hour) }
	expired, _, _ := expiredIss.Issue("user-1")

	otherIss, _ := newPair(t)
	foreign, _, _ := otherIss.Issue("user-1")

	tests := []struct {
		name, token, reason string
	}{
		{"missing", "", ReasonMissing},
		{"expired", expired, ReasonExpired},
		{"signed by another key", foreign, ReasonInvalid},
		{"garbage", "not.a.jwt", ReasonInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ver.Verify(tt.token)
			if got := reasonOf(err); got != tt.reason {
				t.Fatalf("reason = %q (err %v), want %q", got, err, tt.reason)
			}
		})
	}
}
