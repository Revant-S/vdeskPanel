package auth

import (
	"context"
	"sync"

	"golang.org/x/oauth2"
)

// SwitchableSource lets a mounted vault move to a new Google sign-in without rebuilding its
// Drive client.
type SwitchableSource struct {
	mu   sync.Mutex
	base oauth2.TokenSource
}

func NewSwitchableSource(base oauth2.TokenSource) *SwitchableSource {
	return &SwitchableSource{base: base}
}

func (s *SwitchableSource) Switch(base oauth2.TokenSource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.base = base
}

func (s *SwitchableSource) Token() (*oauth2.Token, error) {
	return s.current().Token()
}

// RefreshToken passes a forced refresh through to the current source, if it supports one.
func (s *SwitchableSource) RefreshToken(ctx context.Context) error {
	refresher, ok := s.current().(interface{ RefreshToken(context.Context) error })
	if !ok {
		return nil
	}
	return refresher.RefreshToken(ctx)
}

func (s *SwitchableSource) current() oauth2.TokenSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.base
}
