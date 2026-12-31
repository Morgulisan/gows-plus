package sqlstorage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.mau.fi/whatsmeow/types"
)

// This rebuildable, fork-only cache is deliberately separate from both
// whatsmeow's tables and the upstream migration sequence. Older GOWS images
// can open the same session on rollback without a schema downgrade.
func (gc *GContainer) LoadArchiveCache(ctx context.Context, account types.JID) ([]byte, error) {
	_, err := gc.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS gows_archive_cache (
		our_jid TEXT PRIMARY KEY, data TEXT NOT NULL
	)`)
	if err != nil || account.IsEmpty() {
		return nil, err
	}
	var data string
	err = gc.db.GetContext(ctx, &data, `SELECT data FROM gows_archive_cache WHERE our_jid = $1`, account.String())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return []byte(data), err
}

func (gc *GContainer) SaveArchiveCache(ctx context.Context, account types.JID, data []byte) error {
	_, err := gc.db.ExecContext(ctx, `INSERT INTO gows_archive_cache (our_jid, data) VALUES ($1, $2)
		ON CONFLICT (our_jid) DO UPDATE SET data = excluded.data`, account.String(), string(data))
	return err
}

// HasIncomingAfter checks only indexed message metadata. An outgoing message
// must not mask a preceding inbound message; receipts and reactions don't count.
func (gc *GContainer) HasIncomingAfter(ctx context.Context, aliases []types.JID, through int64) (bool, error) {
	var found bool
	// WhatsApp ranges have second precision. Match the timestamp format used
	// by go-sqlite3 and include the first instant of the following second.
	err := gc.db.GetContext(ctx, &found, `SELECT EXISTS (SELECT 1 FROM gows_messages
		WHERE jid IN ($1, $2) AND is_real = TRUE AND from_me = FALSE AND timestamp >= $3)`,
		aliases[0].String(), aliases[len(aliases)-1].String(), time.Unix(through+1, 0).UTC())
	return found, err
}
