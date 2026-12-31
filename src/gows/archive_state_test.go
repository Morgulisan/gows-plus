package gows

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikeapro/gows/storage"
	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

func TestEffectiveArchive(t *testing.T) {
	ctx := context.Background()
	g, err := BuildSession(ctx, waLog.Noop, "sqlite3", filepath.Join(t.TempDir(), "cache.db")+"?_foreign_keys=on", nil, DefaultStorageConfig())
	require.NoError(t, err)
	t.Cleanup(g.Stop)
	own := types.NewJID("100", types.DefaultUserServer)
	g.Store.ID = &own
	pn, lid := types.NewJID("200", types.DefaultUserServer), types.NewJID("300", types.HiddenUserServer)
	ids := []types.JID{lid, pn}
	check := func(want *bool) {
		t.Helper()
		got, err := g.EffectiveArchive(ctx, ids, true)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	put := func(jid types.JID, id string, sec int64, fromMe, real bool) {
		t.Helper()
		status := storage.StatusDeliveryAck
		msg := &events.Message{Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: jid, Sender: jid, IsFromMe: fromMe},
			Timestamp:     time.Unix(sec, 0).UTC(), ID: id,
		}, Message: &waE2E.Message{}}
		require.NoError(t, g.Storage.Messages.UpsertOneMessage(&storage.StoredMessage{Message: msg, Status: &status, IsReal: real}))
	}
	mark := func(chat types.JID, sec, through int64, archived, full bool) {
		g.handleArchiveEvent(&events.Archive{JID: chat, Timestamp: time.Unix(sec, 0), FromFullSync: full,
			Action: &waSyncAction.ArchiveChatAction{Archived: proto.Bool(archived), MessageRange: &waSyncAction.SyncActionMessageRange{LastMessageTimestamp: proto.Int64(through)}}})
	}
	setting := func(sec int64, auto bool) {
		g.handleArchiveEvent(&events.UnarchiveChatsSetting{Timestamp: time.Unix(sec, 0), Action: &waSyncAction.UnarchiveChatsSetting{UnarchiveChats: proto.Bool(auto)}})
	}
	check(nil) // old raw flag, no metadata yet
	mark(lid, 120, 100, true, true)
	g.handleArchiveEvent(&events.AppStateSyncComplete{Name: appstate.WAPatchRegularHigh})
	check(nil) // no partially published snapshot
	g.handleArchiveEvent(&events.AppStateSyncComplete{Name: appstate.WAPatchRegularLow})
	put(lid, "same-second", 100, false, true)
	put(pn, "outgoing", 130, true, true)
	put(lid, "reaction", 140, false, false)
	check(proto.Bool(true))
	put(pn, "incoming-before-outgoing", 101, false, true)
	check(nil) // setting unknown, newer inbound
	setting(90, true)
	check(proto.Bool(false))
	setting(140, false)
	check(proto.Bool(true))
	setting(92, true) // delayed event must not overwrite the newer setting
	check(proto.Bool(true))
	mark(lid, 145, 140, false, false)
	mark(lid, 141, 140, true, false)
	mark(pn, 150, 140, true, false) // stale PN index cannot mask the LID unarchive
	check(proto.Bool(false))
	setting(160, true)
	mark(lid, 165, 0, true, false) // no range: fall back to action time
	check(proto.Bool(true))
	put(lid, "new-lid-message", 166, false, true)
	check(proto.Bool(false))
	require.NoError(t, g.initArchives())
	require.True(t, g.archives.state.Complete)
	check(proto.Bool(false))
	// A PN-only echo after migration is not proof of a successful archive.
	mark(pn, 170, 170, true, true)
	g.handleArchiveEvent(&events.AppStateSyncComplete{Name: appstate.WAPatchRegularLow})
	check(nil)
	mark(lid, 175, 175, true, false)
	check(proto.Bool(true))
	// Never apply cached state to a different account.
	other := types.NewJID("101", types.DefaultUserServer)
	g.Store.ID = &other
	require.NoError(t, g.initArchives())
	check(nil)
}
