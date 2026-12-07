package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sync"
)

const maxFailedAttempts = 5

var (
	ErrInvalidPIN = errors.New("invalid pin")
	ErrLockedOut  = errors.New("too many failed attempts")
)

type Service struct {
	mu       sync.Mutex
	pin      string
	failures int
	tokens   map[string]struct{}
}

func NewService() (*Service, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return nil, fmt.Errorf("generate pin: %w", err)
	}
	return &Service{
		pin:    fmt.Sprintf("%06d", n.Int64()),
		tokens: make(map[string]struct{}),
	}, nil
}

func (s *Service) PIN() string {
	return s.pin
}

func (s *Service) ExchangePIN(pin string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failures >= maxFailedAttempts {
		return "", ErrLockedOut
	}
	if subtle.ConstantTimeCompare([]byte(pin), []byte(s.pin)) != 1 {
		s.failures++
		return "", ErrInvalidPIN
	}
	s.failures = 0
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	tok := hex.EncodeToString(buf)
	s.tokens[tok] = struct{}{}
	return tok, nil
}

func (s *Service) ValidateToken(token string) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.tokens[token]
	return ok
}
