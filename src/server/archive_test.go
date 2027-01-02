package server

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikeapro/gows/storage"
	"github.com/devlikeapro/gows/storage/sqlstorage"
	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestArchivePatchMergedHistory(t *testing.T) {
	ctx := context.Background()
	c, err := sqlstorage.New("sqlite3", filepath.Join(t.TempDir(), "archive.db")+"?_foreign_keys=on", waLog.Noop)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.LIDMap.PutLIDMapping(ctx, testLID, testPN))
	messages := c.NewMessageStorage()
	put := func(chat types.JID, id string, sec int64, fromMe, real bool) {
		t.Helper()
		status := storage.StatusDeliveryAck
		msg := &events.Message{Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: testLID, IsFromMe: fromMe, IsGroup: chat.Server == types.GroupServer},
			ID:            id, Timestamp: time.Unix(sec, 0).UTC(),
		}, Message: &waE2E.Message{}}
		require.NoError(t, messages.UpsertOneMessage(&storage.StoredMessage{Message: msg, Status: &status, IsReal: real}))
	}
	put(testPN, "sent", 100, true, true)
	put(testLID, "received", 110, false, true)
	put(testPN, "receipt", 120, true, false)
	for _, input := range []types.JID{testPN, testLID} {
		patch, err := archivePatch(ctx, messages, testAltJID, input, true, time.Unix(500, 0))
		require.NoError(t, err)
		// Archive + unpin for the LID first, then the same pair for the PN.
		require.Len(t, patch.Mutations, 4)
		require.Equal(t, []string{appstate.IndexArchive, testLID.String()}, patch.Mutations[0].Index)
		require.Equal(t, testLID.String(), patch.Mutations[1].Index[1])
		require.Equal(t, []string{appstate.IndexArchive, testPN.String()}, patch.Mutations[2].Index)
		require.Equal(t, testPN.String(), patch.Mutations[3].Index[1])
		for i, chat := range map[int]types.JID{0: testLID, 2: testPN} {
			r := patch.Mutations[i].Value.GetArchiveChatAction().GetMessageRange()
			require.EqualValues(t, 110, r.GetLastMessageTimestamp())
			require.Len(t, r.GetMessages(), 1)
			require.Equal(t, "received", r.Messages[0].Key.GetID())
			require.Equal(t, chat.String(), r.Messages[0].Key.GetRemoteJID())
		}
	}
	put(testPN, "latest-sent", 130, true, true)
	patch, err := archivePatch(ctx, messages, testAltJID, testLID, false, time.Now())
	require.NoError(t, err)
	require.Len(t, patch.Mutations, 2)
	require.Equal(t, testPN.String(), patch.Mutations[1].Index[1])
	key := patch.Mutations[0].Value.GetArchiveChatAction().GetMessageRange().Messages[0].Key
	require.Equal(t, "latest-sent", key.GetID())
	require.Equal(t, testLID.String(), key.GetRemoteJID())
	require.True(t, key.GetFromMe())
	require.Equal(t, testPN.String(), patch.Mutations[1].Value.GetArchiveChatAction().GetMessageRange().Messages[0].Key.GetRemoteJID())

	// A group with the same numeric prefix as a PN is not a direct chat.
	group := types.NewJID(testPN.User, types.GroupServer)
	put(group, "group-real", 105, false, true)
	put(group, "group-system", 140, false, false)
	patch, err = archivePatch(ctx, messages, nil, group, true, time.Now())
	require.NoError(t, err)
	require.Len(t, patch.Mutations, 2)
	key = patch.Mutations[0].Value.GetArchiveChatAction().GetMessageRange().Messages[0].Key
	require.Equal(t, "group-real", key.GetID())
	require.Equal(t, testLID.String(), key.GetParticipant())
	require.Equal(t, group.String(), key.GetRemoteJID())
}

func TestArchivePatchUnknownAlias(t *testing.T) {
	alt := func(context.Context, types.JID) (types.JID, error) { return types.EmptyJID, nil }
	ids, err := chatAliases(context.Background(), alt, testPN)
	require.NoError(t, err)
	require.Equal(t, []types.JID{testPN}, ids)
	broken := func(context.Context, types.JID) (types.JID, error) { return types.EmptyJID, errors.New("offline") }
	_, err = archivePatch(context.Background(), nil, broken, testPN, true, time.Now())
	require.ErrorContains(t, err, "offline")
}
