package session

import (
	"context"
	"errors"
	"os"
)

var ErrCleanup = errors.New("Personal access disabled. Unlock the keyring and run tidal auth logout to finish cleanup.")

// Purge commits the disabled session, evidence removal and cleanup identity
// together. A crash at any subsequent point leaves logout safe to repeat.
func (s *Personal) Logout(ctx context.Context, purge func(context.Context, string, string) error) error {
	client, id, err := s.Profile.LogoutCleanup(ctx)
	if err != nil {
		return err
	}
	if id == "" {
		id, _, _, err = s.Profile.Session(ctx)
		if err != nil || id == "" {
			return err
		}
		client, _, _, err = s.Profile.AppSettings(ctx)
		if err != nil {
			return err
		}
		if err = purge(ctx, client, id); err != nil {
			return err
		}
	}
	service := UserService(client)
	if err := s.Ring.Delete(service, id); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrCleanup
	}
	if _, err := s.Ring.Get(service, id); !errors.Is(err, os.ErrNotExist) {
		return ErrCleanup
	}
	return s.Profile.FinishLogout(ctx, client, id)
}
