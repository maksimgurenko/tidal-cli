package session

import (
	"os"

	ss "github.com/zalando/go-keyring/secret_service"
)

// SecretService uses go-keyring's Linux adapter without requesting an
// interactive unlock. A locked collection or item is an access failure.
type SecretService struct{}

func openRing() (*ss.SecretService, error) {
	s, err := ss.NewSecretService()
	if err != nil {
		return nil, ErrKeyring
	}
	locked, err := s.GetLoginCollection().GetProperty("org.freedesktop.Secret.Collection.Locked")
	if err != nil || locked.Value() != false {
		return nil, ErrKeyring
	}
	return s, nil
}

func attrs(service, user string) map[string]string {
	return map[string]string{"service": service, "username": user}
}

func (ring SecretService) Set(service, user, value string) error {
	s, err := openRing()
	if err != nil {
		return err
	}
	session, err := s.OpenSession()
	if err != nil {
		return ErrKeyring
	}
	defer s.Close(session)
	if err := s.CreateItem(s.GetLoginCollection(), "tidal-cli "+service, attrs(service, user), ss.NewSecret(session.Path(), value)); err != nil {
		return ErrKeyring
	}
	// A dismissed creation prompt may return without persisting the value.
	if saved, err := ring.Get(service, user); err != nil || saved != value {
		return ErrKeyring
	}
	return nil
}

func (SecretService) Get(service, user string) (string, error) {
	s, err := openRing()
	if err != nil {
		return "", err
	}
	items, err := s.SearchItems(s.GetLoginCollection(), attrs(service, user))
	if err != nil || len(items) > 1 {
		return "", ErrKeyring
	}
	if len(items) == 0 {
		return "", os.ErrNotExist
	}
	session, err := s.OpenSession()
	if err != nil {
		return "", ErrKeyring
	}
	defer s.Close(session)
	value, err := s.GetSecret(items[0], session.Path())
	if err != nil {
		return "", ErrKeyring
	}
	return string(value.Value), nil
}

func (SecretService) Delete(service, user string) error {
	s, err := openRing()
	if err != nil {
		return err
	}
	items, err := s.SearchItems(s.GetLoginCollection(), attrs(service, user))
	if err != nil {
		return ErrKeyring
	}
	for _, item := range items {
		if s.Delete(item) != nil {
			return ErrKeyring
		}
	}
	return nil
}
