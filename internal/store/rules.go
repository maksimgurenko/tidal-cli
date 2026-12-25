package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// LoadRules returns nil for an unused name on this account.
func (p *Profile) LoadRules(ctx context.Context, account, name string) ([]string, error) {
	var raw string
	err := p.db.QueryRowContext(ctx, "SELECT instructions FROM selection_rules WHERE account_id=? AND name=?", account, name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	var args []string
	if json.Unmarshal([]byte(raw), &args) != nil || len(args) == 0 {
		return nil, errors.New("invalid saved selection")
	}
	return args, nil
}

// SaveRules is insert-only, even when called without a prior name check.
func (p *Profile) SaveRules(ctx context.Context, account, name string, args []string) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(ctx, "INSERT INTO selection_rules(account_id,name,instructions) VALUES(?,?,?)", account, name, string(raw))
	return storageError(err)
}

const rulesMigration = `CREATE TABLE selection_rules (
 account_id TEXT NOT NULL CHECK(account_id <> ''),
 name TEXT NOT NULL CHECK(name <> ''),
 instructions TEXT NOT NULL CHECK(json_array_length(instructions) > 0),
 PRIMARY KEY(account_id,name)
) STRICT`
