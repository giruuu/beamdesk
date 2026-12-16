package auth

import (
	"errors"
	"testing"
)

func TestExchangePINAndValidateToken(t *testing.T) {
	svc, err := NewService()
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if len(svc.PIN()) != 6 {
		t.Fatalf("expected 6-digit PIN, got %q", svc.PIN())
	}

	tok, err := svc.ExchangePIN(svc.PIN())
	if err != nil {
		t.Fatalf("ExchangePIN(valid) error = %v", err)
	}
	if !svc.ValidateToken(tok) {
		t.Fatalf("ValidateToken(issued) = false, want true")
	}
	if svc.ValidateToken("bogus-token") {
		t.Fatalf("ValidateToken(bogus) = true, want false")
	}
}

func TestLockoutAfterFiveFailedAttempts(t *testing.T) {
	svc, err := NewService()
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	for i := 0; i < 5; i++ {
		_, err := svc.ExchangePIN("000000")
		if svc.PIN() == "000000" {
			t.Skip("generated PIN happened to be 000000")
		}
		if !errors.Is(err, ErrInvalidPIN) {
			t.Fatalf("attempt %d: got %v, want ErrInvalidPIN", i+1, err)
		}
	}
	_, err = svc.ExchangePIN(svc.PIN())
	if !errors.Is(err, ErrLockedOut) {
		t.Fatalf("after 5 failures: got %v, want ErrLockedOut", err)
	}
}

func TestResetPIN(t *testing.T) {
	s, err := NewService()
	if err != nil {
		t.Fatal(err)
	}
	old := s.PIN()
	for i := 5; i > 0; i-- {
		if s.RemainingAttempts() != i || s.IsLockedOut() {
			t.Fatal("incorrect remaining attempts")
		}
		s.ExchangePIN("wrong")
	}
	if !s.IsLockedOut() || s.RemainingAttempts() != 0 {
		t.Fatal("expected lockout")
	}
	pin, err := s.ResetPIN()
	if err != nil || pin == old || len(pin) != 6 || pin != s.PIN() || s.IsLockedOut() || s.RemainingAttempts() != 5 {
		t.Fatal("failed to reset PIN", err)
	}
	if _, err := s.ExchangePIN(pin); err != nil {
		t.Fatal(err)
	}
}
