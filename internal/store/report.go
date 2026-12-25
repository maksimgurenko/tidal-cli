package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

const reportsMigration = `
 ALTER TABLE proposals ADD COLUMN progress TEXT CHECK(progress IS NULL OR json_valid(progress));
 CREATE TABLE logout_cleanup (
 id INTEGER PRIMARY KEY CHECK(id=1), client_id TEXT NOT NULL, account_id TEXT NOT NULL
 ) STRICT;
 CREATE TRIGGER require_inspection AFTER UPDATE OF state, progress ON proposals
 WHEN NEW.state IN ('failed','partial','recoverable','unverified')
 OR (NEW.state IN ('stopped','stale','expired') AND
     (json_array_length(NEW.progress,'$.Verified')>0 OR
      json_array_length(NEW.progress,'$.Failed')>0 OR
      json_array_length(NEW.progress,'$.Unverified')>0))
 BEGIN
  UPDATE proposals SET inspection=1 WHERE id=NEW.id;
 END`

// No other execution can own a marker once we acquire the profile lock.
// Reconcile before expiry, without changing evidence or uncertain outcomes.
func (p *Profile) recoverReports(ctx context.Context) error {
	_, err := p.db.ExecContext(ctx, `UPDATE proposals SET revision=revision+1,
 state=CASE state WHEN 'checking' THEN 'stopped' ELSE 'unverified' END
 WHERE state IN ('checking','in-flight') AND
 (client_id,account_id) IN (SELECT client_id,account_id FROM app_settings JOIN personal_session USING(id))`)
	return storageError(err)
}

func (p *Profile) ActiveScope(ctx context.Context) (review.Scope, error) {
	var s review.Scope
	err := p.db.QueryRowContext(ctx, "SELECT client_id,account_id FROM app_settings JOIN personal_session USING(id)").Scan(&s.ClientID, &s.AccountID)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	return s, storageError(err)
}

func (p *Profile) Summaries(ctx context.Context, s review.Scope) ([]review.Summary, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT id,state,deadline FROM proposals WHERE client_id=? AND account_id=? ORDER BY rowid`, s.ClientID, s.AccountID)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var results []review.Summary
	for rows.Next() {
		var r review.Summary
		var d string
		if err := rows.Scan(&r.ID, &r.State, &d); err != nil {
			return nil, storageError(err)
		}
		r.Deadline, err = time.Parse(time.RFC3339Nano, d)
		if err != nil {
			return nil, review.ErrUnusable
		}
		results = append(results, r)
	}
	return results, storageError(rows.Err())
}

func oneProposal(result sql.Result, err error) error {
	if err != nil {
		return storageError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return storageError(err)
	}
	if n != 1 {
		return review.ErrUnusable
	}
	return nil
}

func (p *Profile) CloseProposal(ctx context.Context, s review.Scope, id, from, to string) error {
	if !(from == "pending" && (to == "rejected" || to == "expired") || from == "recoverable" && to == "expired") {
		return review.ErrUnusable
	}
	return oneProposal(p.db.ExecContext(ctx, `UPDATE proposals SET state=?,revision=revision+1
 WHERE id=? AND client_id=? AND account_id=? AND state=?`, to, id, s.ClientID, s.AccountID, from))
}

// Delivered runs under a fresh lock after a successful flush.
func (p *Profile) Delivered(ctx context.Context, r review.Proposal, show bool) error {
	remove, inspect := r.Delivery(show)
	if !remove && !inspect {
		return nil
	}
	active, err := p.ActiveScope(ctx)
	if err != nil {
		return err
	}
	if active != r.Scope {
		return review.ErrUnusable
	}
	query := "DELETE FROM proposals"
	if inspect {
		query = "UPDATE proposals SET inspection=0,revision=revision+1"
	}
	return oneProposal(p.db.ExecContext(ctx, query+" WHERE id=? AND client_id=? AND account_id=? AND revision=? AND state=?", r.ID, r.ClientID, r.AccountID, r.Revision, r.State))
}

func (p *Profile) LogoutCleanup(ctx context.Context) (client, id string, err error) {
	err = p.db.QueryRowContext(ctx, "SELECT client_id, account_id FROM logout_cleanup WHERE id=1").Scan(&client, &id)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return client, id, storageError(err)
}

func (p *Profile) Purge(ctx context.Context, client, id string) error {
	s := review.Scope{ClientID: client, AccountID: music.AccountID(id)}
	if err := p.CheckReports(ctx, s); err != nil {
		return err
	}
	return p.atomic(ctx, func(tx *sql.Tx) error {
		if err := oneProposal(tx.ExecContext(ctx, `INSERT INTO logout_cleanup SELECT id,client_id,account_id FROM app_settings JOIN personal_session USING(id) WHERE client_id=? AND account_id=?`, client, id)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM proposals WHERE client_id=? AND account_id=?", client, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM personal_session WHERE account_id=?", id)
		return err
	})
}

func (p *Profile) FinishLogout(ctx context.Context, client, id string) error {
	_, err := p.db.ExecContext(ctx, "DELETE FROM logout_cleanup WHERE client_id=? AND account_id=?", client, id)
	return storageError(err)
}
