package gows

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
)

func TestBuildChatArchive_ArchivesAndUnpins(t *testing.T) {
	jid := types.NewJID("4915100000000", types.DefaultUserServer)
	ts := time.Unix(1798145118, 0)
	last := &types.MessageInfo{
		MessageSource: types.MessageSource{Chat: jid, Sender: jid},
		ID:            "ABC",
		Timestamp:     ts,
	}

	patch := BuildChatArchive(jid, true, last, time.Now())

	assert.Equal(t, appstate.WAPatchRegularLow, patch.Type)
	require.Len(t, patch.Mutations, 2)
	assert.Equal(t, []string{appstate.IndexArchive, jid.String()}, patch.Mutations[0].Index)
	action := patch.Mutations[0].Value.GetArchiveChatAction()
	require.NotNil(t, action)
	assert.True(t, action.GetArchived())
	assert.Equal(t, ts.Unix(), action.GetMessageRange().GetLastMessageTimestamp())
	require.Len(t, action.GetMessageRange().GetMessages(), 1)
	key := action.GetMessageRange().GetMessages()[0].GetKey()
	assert.Equal(t, "ABC", key.GetID())
	assert.False(t, key.GetFromMe())
	assert.Nil(t, key.Participant)
	assert.False(t, patch.Mutations[1].Value.GetPinAction().GetPinned())
}

func TestBuildChatArchive_UnarchiveKeepsPin(t *testing.T) {
	jid := types.NewJID("4915100000000", types.DefaultUserServer)

	patch := BuildChatArchive(jid, false, nil, time.Unix(1798145118, 0))

	require.Len(t, patch.Mutations, 1)
	action := patch.Mutations[0].Value.GetArchiveChatAction()
	require.NotNil(t, action)
	assert.False(t, action.GetArchived())
	assert.Empty(t, action.GetMessageRange().GetMessages())
}

func TestBuildChatArchive_GroupHasParticipantWithoutDevice(t *testing.T) {
	group := types.NewJID("120363000000000000", types.GroupServer)
	sender := types.JID{User: "4915100000000", Device: 5, Server: types.DefaultUserServer}
	last := &types.MessageInfo{
		MessageSource: types.MessageSource{Chat: group, Sender: sender, IsGroup: true},
		ID:            "ABC",
		Timestamp:     time.Unix(1798145118, 0),
	}

	patch := BuildChatArchive(group, true, last, time.Now())

	key := patch.Mutations[0].Value.GetArchiveChatAction().GetMessageRange().GetMessages()[0].GetKey()
	assert.Equal(t, "4915100000000@s.whatsapp.net", key.GetParticipant())
}

func TestBuildChatArchive_OwnGroupMessageAndMissingParticipant(t *testing.T) {
	group := types.NewJID("100", types.GroupServer)
	last := &types.MessageInfo{
		MessageSource: types.MessageSource{Chat: group, Sender: types.NewJID("123", types.HiddenUserServer), IsGroup: true, IsFromMe: true},
		ID:            "SENT", Timestamp: time.Unix(1234, 0),
	}
	patch := BuildChatArchive(group, true, last, time.Now())
	key := patch.Mutations[0].Value.GetArchiveChatAction().GetMessageRange().Messages[0].Key
	require.True(t, key.GetFromMe())
	require.Nil(t, key.Participant)
	last.IsFromMe, last.Sender = false, types.EmptyJID
	patch = BuildChatArchive(group, true, last, time.Now())
	r := patch.Mutations[0].Value.GetArchiveChatAction().GetMessageRange()
	require.Empty(t, r.Messages)
	require.EqualValues(t, 1234, r.GetLastMessageTimestamp())
}
