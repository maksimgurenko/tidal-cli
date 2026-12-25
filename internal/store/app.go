package store

import (
	"context"
	"database/sql"
	"errors"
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

// AccountCountry is empty while signed out. T09 adds the personal session.
func (p *Profile) AccountCountry(ctx context.Context) (string, error) { return "", ctx.Err() }
