package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// AppSettings returns empty values when no app has been configured.
func (p *Profile) AppSettings(ctx context.Context) (clientID, country, redirect string, err error) {
	err = p.db.QueryRowContext(ctx, "SELECT client_id,country,coalesce(redirect,'') FROM app_settings WHERE id=1").Scan(&clientID, &country, &redirect)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return clientID, country, redirect, storageError(err)
}

func (p *Profile) SaveAppSettings(ctx context.Context, clientID, country, redirect string) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO app_settings (id,client_id,country,redirect)
 VALUES (1,?,?,nullif(?,''))
 ON CONFLICT(id) DO UPDATE SET client_id=excluded.client_id,country=excluded.country,redirect=excluded.redirect`, clientID, country, redirect)
	return storageError(err)
}

// Session holds only public metadata. An empty account means signed out.
func (p *Profile) Session(ctx context.Context) (id, country string, grants []string, err error) {
	var scopes string
	err = p.db.QueryRowContext(ctx, "SELECT account_id,country,grants FROM personal_session WHERE id=1").Scan(&id, &country, &scopes)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil, nil
	}
	if scopes == "-" {
		scopes = ""
	}
	return id, country, strings.Fields(scopes), storageError(err)
}

func (p *Profile) SaveSession(ctx context.Context, id, country string, grants []string) error {
	// The existing schema requires a nonempty string even after all
	// known grants have been withdrawn during a token rotation.
	if len(grants) == 0 {
		grants = []string{"-"}
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO personal_session VALUES(1,?,?,?)
 ON CONFLICT(id) DO UPDATE SET account_id=excluded.account_id,country=excluded.country,grants=excluded.grants`, id, country, strings.Join(grants, " "))
	return storageError(err)
}

func (p *Profile) AccountCountry(ctx context.Context) (string, error) {
	_, country, _, err := p.Session(ctx)
	return country, err
}
