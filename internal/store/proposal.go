package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"tidal-cli/internal/review"
)

const proposalSchema = `CREATE TABLE proposals (
 id TEXT PRIMARY KEY,
 client_id TEXT NOT NULL,
 account_id TEXT NOT NULL,
 payload BLOB NOT NULL,
 state TEXT NOT NULL,
 deadline TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1,
 inspection INTEGER NOT NULL DEFAULT 0
) STRICT`

func (p *Profile) CheckReports(ctx context.Context, scope review.Scope) error {
	var id string
	err := p.db.QueryRowContext(ctx, "SELECT id FROM proposals WHERE client_id=? AND account_id=? AND inspection=1 ORDER BY rowid LIMIT 1", scope.ClientID, scope.AccountID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return storageError(err)
	}
	return &review.InspectionRequired{ID: id}
}

func (p *Profile) InsertProposal(ctx context.Context, scope review.Scope, id string, data []byte) error {
	payload, err := review.Decode(scope, id, data)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(ctx, `INSERT INTO proposals(id,client_id,account_id,payload,state,deadline)
 VALUES(?,?,?,?,'pending',?)`, id, scope.ClientID, scope.AccountID, data, payload.Expires.Format(time.RFC3339Nano))
	return storageError(err)
}

func (p *Profile) Load(ctx context.Context, scope review.Scope, id string) (review.Proposal, error) {
	var data []byte
	var deadline string
	r := review.Proposal{ID: id}
	err := p.db.QueryRowContext(ctx, `SELECT payload,state,deadline,revision FROM proposals
 WHERE id=? AND client_id=? AND account_id=?`, id, scope.ClientID, scope.AccountID).Scan(&data, &r.State, &deadline, &r.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return review.Proposal{}, review.ErrUnusable
	}
	if err != nil {
		return review.Proposal{}, storageError(err)
	}
	r.Payload, err = review.Decode(scope, id, data)
	if err != nil {
		return review.Proposal{}, err
	}
	r.Deadline, err = time.Parse(time.RFC3339Nano, deadline)
	if err != nil || r.State == "pending" && !r.Deadline.Equal(r.Expires) {
		return review.Proposal{}, review.ErrUnusable
	}
	return r, nil
}
