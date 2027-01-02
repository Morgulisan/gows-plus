package gows

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikeapro/gows/storage/sqlstorage"
	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

func TestPreferredChatIndex(t *testing.T) {
	ctx := context.Background()
	g, err := BuildSession(ctx, waLog.Noop, "sqlite3", filepath.Join(t.TempDir(), "index.db")+"?_foreign_keys=on", nil, DefaultStorageConfig())
	require.NoError(t, err)
	t.Cleanup(g.Stop)
	require.True(t, g.chatIndexes)
	own := types.NewJID("100", types.DefaultUserServer)
	g.Store.ID = &own
	pn, lid := types.NewJID("200", types.DefaultUserServer), types.NewJID("300", types.HiddenUserServer)
	ids := []types.JID{lid, pn}
	check := func(want types.JID) {
		t.Helper()
		got, ok, err := g.PreferredChatIndex(ctx, ids)
		require.NoError(t, err)
		require.Equal(t, !want.IsEmpty(), ok)
		require.Equal(t, want, got)
	}
	archive := func(jid types.JID, ms int64, full bool) {
		g.handleChatIndexEvent(&events.Archive{JID: jid, Timestamp: time.UnixMilli(ms),
			Action: &waSyncAction.ArchiveChatAction{Archived: proto.Bool(true)}, FromFullSync: full})
	}

	check(types.EmptyJID) // unknown -> caller falls back to both aliases

	// Known PN (Anna): the phone still writes the PN index.
	archive(pn, 1_000, true)
	check(pn)
	// Known LID: a newer phone mutation of any chat kind on the LID index wins.
	g.handleChatIndexEvent(&events.MarkChatAsRead{JID: lid, Timestamp: time.UnixMilli(2_000)})
	check(lid)
	// A delayed, older PN mutation never overrides the newer observation.
	g.handleChatIndexEvent(&events.Pin{JID: pn, Timestamp: time.UnixMilli(1_500)})
	check(lid)
	g.handleChatIndexEvent(&events.Mute{JID: types.JID{User: pn.User, Server: pn.Server, Device: 1}, Timestamp: time.UnixMilli(3_000)})
	check(pn)

	// Own patches never count, neither as live echo nor in a later snapshot.
	sent := time.UnixMilli(4_000)
	patch := appstate.BuildArchive(lid, true, time.Unix(3, 0), nil)
	patch.Timestamp = sent
	marked, err := g.markOwnAppState(ctx, patch)
	require.NoError(t, err)
	require.Equal(t, sent, marked.Timestamp)
	// A zero timestamp is pinned before sending, as EncodePatch would do later.
	marked, err = g.markOwnAppState(ctx, appstate.BuildArchive(pn, false, time.Unix(3, 0), nil))
	require.NoError(t, err)
	require.False(t, marked.Timestamp.IsZero())
	archive(pn, marked.Timestamp.UnixMilli(), false) // own echo on PN ignored
	archive(lid, sent.UnixMilli(), false)
	g.handleChatIndexEvent(&events.Pin{JID: lid, Timestamp: sent})
	archive(lid, sent.UnixMilli(), true)
	check(pn)
	// The phone touching the same index later still counts.
	archive(lid, 4_001, false)
	check(lid)

	// Builds before this change wrote both aliases with one shared timestamp.
	pn2, lid2 := types.NewJID("201", types.DefaultUserServer), types.NewJID("301", types.HiddenUserServer)
	ids = []types.JID{lid2, pn2}
	archive(lid2, 5_000, true)
	archive(pn2, 5_000, true)
	g.handleChatIndexEvent(&events.Pin{JID: lid2, Timestamp: time.UnixMilli(5_000)})
	g.handleChatIndexEvent(&events.Pin{JID: pn2, Timestamp: time.UnixMilli(5_000)})
	check(types.EmptyJID)
	g.handleChatIndexEvent(&events.Star{ChatJID: pn2, Timestamp: time.UnixMilli(4_500)})
	check(pn2)

	// Groups are never recorded nor resolved.
	group := types.NewJID("200", types.GroupServer)
	archive(group, 6_000, false)
	rows, err := g.container.LoadChatIndexSeen(ctx, own, []types.JID{group})
	require.NoError(t, err)
	require.Empty(t, rows)
	_, ok, err := g.PreferredChatIndex(ctx, []types.JID{group})
	require.NoError(t, err)
	require.False(t, ok)

	// Observations are per account.
	other := types.NewJID("101", types.DefaultUserServer)
	g.Store.ID = &other
	ids = []types.JID{lid, pn}
	check(types.EmptyJID)
	g.Store.ID = &own
	check(lid)

	// One regular_low snapshot per account bootstraps the metadata.
	require.True(t, g.chatIndexNeedsBootstrap())
	g.handleChatIndexEvent(&events.AppStateSyncComplete{Name: appstate.WAPatchRegularHigh})
	require.True(t, g.chatIndexNeedsBootstrap())
	g.handleChatIndexEvent(&events.AppStateSyncComplete{Name: appstate.WAPatchRegularLow})
	require.False(t, g.chatIndexNeedsBootstrap())
	check(lid)
}

func TestMutationChatIndex(t *testing.T) {
	pn, lid := types.NewJID("200", types.DefaultUserServer), types.NewJID("300", types.HiddenUserServer)
	for _, m := range appstate.BuildArchive(pn, true, time.Unix(1, 0), nil).Mutations {
		jid, kind, ok := mutationChatIndex(m.Index)
		require.True(t, ok)
		require.Equal(t, pn, jid)
		require.Contains(t, []string{appstate.IndexArchive, appstate.IndexPin}, kind)
	}
	m := appstate.BuildLabelChat(lid, "7", true).Mutations[0]
	jid, kind, ok := mutationChatIndex(m.Index)
	require.True(t, ok)
	require.Equal(t, lid, jid)
	require.Equal(t, appstate.IndexLabelAssociationChat, kind)
	_, _, ok = mutationChatIndex(appstate.BuildArchive(types.NewJID("1", types.GroupServer), true, time.Unix(1, 0), nil).Mutations[0].Index)
	require.False(t, ok)
	_, _, ok = mutationChatIndex([]string{appstate.IndexSettingPushName})
	require.False(t, ok)
	// Rows that mention neither alias or the bootstrap marker are ignored.
	_, ok = preferredIndex([]types.JID{lid, pn}, []sqlstorage.ChatIndexSeen{{JID: "", Kind: sqlstorage.ChatIndexBootstrapKind, TsMS: 9}})
	require.False(t, ok)
	// Two aliases on the same server are not a PN/LID pair.
	_, ok = preferredIndex([]types.JID{pn, pn}, []sqlstorage.ChatIndexSeen{{JID: pn.String(), Kind: "archive", TsMS: 9}})
	require.False(t, ok)
}
