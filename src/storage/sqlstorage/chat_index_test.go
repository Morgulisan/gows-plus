package sqlstorage

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestChatIndexStorage(t *testing.T) {
	ctx := context.Background()
	c, err := New("sqlite3", filepath.Join(t.TempDir(), "index.db")+"?_foreign_keys=on", waLog.Noop)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	// Idempotent and additive: an existing row survives a second "migration".
	require.NoError(t, c.EnsureChatIndexTables(ctx))
	own := types.NewJID("100", types.DefaultUserServer)
	pn, lid := types.NewJID("200", types.DefaultUserServer), types.NewJID("300", types.HiddenUserServer)
	require.NoError(t, c.ObserveChatIndex(ctx, own, pn.String(), "archive", 10))
	require.NoError(t, c.EnsureChatIndexTables(ctx))

	load := func() []ChatIndexSeen {
		t.Helper()
		rows, err := c.LoadChatIndexSeen(ctx, own, []types.JID{lid, pn})
		require.NoError(t, err)
		return rows
	}
	require.Equal(t, []ChatIndexSeen{{pn.String(), "archive", 10}}, load())
	require.NoError(t, c.ObserveChatIndex(ctx, own, pn.String(), "archive", 5)) // older: ignored
	require.Equal(t, []ChatIndexSeen{{pn.String(), "archive", 10}}, load())

	require.NoError(t, c.MarkOwnAppState(ctx, own, lid.String(), "archive", 20))
	require.NoError(t, c.ObserveChatIndex(ctx, own, lid.String(), "archive", 20)) // own echo
	require.NoError(t, c.ObserveChatIndex(ctx, own, lid.String(), "pin_v1", 20))  // other kind counts
	require.NoError(t, c.ObserveChatIndex(ctx, own, pn.String(), "archive", 20))  // other index counts
	require.ElementsMatch(t, []ChatIndexSeen{{lid.String(), "pin_v1", 20}, {pn.String(), "archive", 20}}, load())

	other := types.NewJID("101", types.DefaultUserServer)
	rows, err := c.LoadChatIndexSeen(ctx, other, []types.JID{lid, pn})
	require.NoError(t, err)
	require.Empty(t, rows)

	done, err := c.ChatIndexBootstrapped(ctx, own)
	require.NoError(t, err)
	require.False(t, done)
	require.NoError(t, c.MarkChatIndexBootstrapped(ctx, own, 30))
	done, err = c.ChatIndexBootstrapped(ctx, own)
	require.NoError(t, err)
	require.True(t, done)
	require.Len(t, load(), 2) // marker never shows up as a chat
}
