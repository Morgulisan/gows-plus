package sqlstorage

import (
	"context"

	"go.mau.fi/whatsmeow/types"
)

// ChatIndexSeen is the newest app state action timestamp observed for one
// chat index JID (PN or LID) and one action kind ("archive", "pin_v1", ...).
type ChatIndexSeen struct {
	JID  string `db:"jid"`
	Kind string `db:"kind"`
	TsMS int64  `db:"ts_ms"`
}

// ChatIndexBootstrapKind marks an account whose regular_low snapshot has been
// observed once. The row uses an empty JID and never matches a chat.
const ChatIndexBootstrapKind = "_bootstrap"

// Like gows_archive_cache, these fork-only tables are created outside the
// upstream migration sequence, so older images open the same session without
// a schema downgrade. Both are additive and rebuildable.
func (gc *GContainer) EnsureChatIndexTables(ctx context.Context) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS gows_chat_index_seen (
			our_jid TEXT NOT NULL, jid TEXT NOT NULL, kind TEXT NOT NULL, ts_ms BIGINT NOT NULL,
			PRIMARY KEY (our_jid, jid, kind)
		)`,
		`CREATE TABLE IF NOT EXISTS gows_app_state_own (
			our_jid TEXT NOT NULL, jid TEXT NOT NULL, kind TEXT NOT NULL, ts_ms BIGINT NOT NULL,
			PRIMARY KEY (our_jid, jid, kind)
		)`,
	} {
		if _, err := gc.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// MarkOwnAppState remembers the action timestamp of a mutation this client is
// about to send. A server snapshot keeps only the newest value per index, so
// the newest own timestamp per (jid, kind) is enough to recognise the echo.
func (gc *GContainer) MarkOwnAppState(ctx context.Context, account types.JID, jid, kind string, tsMS int64) error {
	_, err := gc.db.ExecContext(ctx, `INSERT INTO gows_app_state_own (our_jid, jid, kind, ts_ms) VALUES ($1, $2, $3, $4)
		ON CONFLICT (our_jid, jid, kind) DO UPDATE SET ts_ms = excluded.ts_ms`,
		account.String(), jid, kind, tsMS)
	return err
}

// ObserveChatIndex records a mutation from the app state server unless it is
// the echo of one of our own patches. Older timestamps never win.
func (gc *GContainer) ObserveChatIndex(ctx context.Context, account types.JID, jid, kind string, tsMS int64) error {
	_, err := gc.db.ExecContext(ctx, `INSERT INTO gows_chat_index_seen (our_jid, jid, kind, ts_ms)
		SELECT CAST($1 AS TEXT), CAST($2 AS TEXT), CAST($3 AS TEXT), CAST($4 AS BIGINT)
		WHERE NOT EXISTS (SELECT 1 FROM gows_app_state_own o
			WHERE o.our_jid = CAST($1 AS TEXT) AND o.jid = CAST($2 AS TEXT) AND o.kind = CAST($3 AS TEXT) AND o.ts_ms = CAST($4 AS BIGINT))
		ON CONFLICT (our_jid, jid, kind) DO UPDATE SET ts_ms = excluded.ts_ms
		WHERE excluded.ts_ms > gows_chat_index_seen.ts_ms`,
		account.String(), jid, kind, tsMS)
	return err
}

// LoadChatIndexSeen returns all observations for the given index JIDs.
func (gc *GContainer) LoadChatIndexSeen(ctx context.Context, account types.JID, jids []types.JID) ([]ChatIndexSeen, error) {
	var rows []ChatIndexSeen
	for _, jid := range jids {
		var part []ChatIndexSeen
		err := gc.db.SelectContext(ctx, &part, `SELECT jid, kind, ts_ms FROM gows_chat_index_seen
			WHERE our_jid = $1 AND jid = $2`, account.String(), jid.String())
		if err != nil {
			return nil, err
		}
		rows = append(rows, part...)
	}
	return rows, nil
}

func (gc *GContainer) ChatIndexBootstrapped(ctx context.Context, account types.JID) (bool, error) {
	var found bool
	err := gc.db.GetContext(ctx, &found, `SELECT EXISTS (SELECT 1 FROM gows_chat_index_seen
		WHERE our_jid = $1 AND jid = '' AND kind = $2)`, account.String(), ChatIndexBootstrapKind)
	return found, err
}

func (gc *GContainer) MarkChatIndexBootstrapped(ctx context.Context, account types.JID, tsMS int64) error {
	_, err := gc.db.ExecContext(ctx, `INSERT INTO gows_chat_index_seen (our_jid, jid, kind, ts_ms) VALUES ($1, '', $2, $3)
		ON CONFLICT (our_jid, jid, kind) DO UPDATE SET ts_ms = excluded.ts_ms`,
		account.String(), ChatIndexBootstrapKind, tsMS)
	return err
}
