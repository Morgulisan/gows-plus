package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/devlikeapro/gows/gows"
	"github.com/devlikeapro/gows/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type fakeSettings map[types.JID]types.LocalChatSettings

func (f fakeSettings) GetChatSettings(_ context.Context, chat types.JID) (types.LocalChatSettings, error) {
	return f[chat], nil
}

type brokenSettings struct{}

func (brokenSettings) GetChatSettings(context.Context, types.JID) (types.LocalChatSettings, error) {
	return types.LocalChatSettings{}, errors.New("broken")
}

var (
	testPN  = types.NewJID("4915100000000", types.DefaultUserServer)
	testLID = types.NewJID("111", types.HiddenUserServer)
)

func testAltJID(_ context.Context, jid types.JID) (types.JID, error) {
	switch jid {
	case testPN:
		return testLID, nil
	case testLID:
		return testPN, nil
	}
	return types.EmptyJID, nil
}

func chatFields(t *testing.T, reader chatSettingsReader, jid types.JID) map[string]any {
	chats := []*storage.StoredChat{{Jid: jid, Name: "Test"}}
	data, err := json.Marshal(addChatSettings(context.Background(), waLog.Noop, reader, testAltJID, (&gows.GoWS{}).EffectiveArchive, chats)[0])
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(data, &fields))
	assert.Equal(t, "Test", fields["Name"])
	return fields
}

func TestAddChatSettings_FindsSettingsByLIDAndPhone(t *testing.T) {
	archived := types.LocalChatSettings{Found: true, Archived: true}
	for _, stored := range []types.JID{testPN, testLID} {
		for _, listed := range []types.JID{testPN, testLID} {
			fields := chatFields(t, fakeSettings{stored: archived}, listed)
			assert.Equal(t, true, fields["Archived"], "stored %s listed %s", stored, listed)
			assert.Equal(t, false, fields["Pinned"])
		}
	}
}

func TestAddChatSettings_PrefersLID(t *testing.T) {
	reader := fakeSettings{
		testPN:  {Found: true, Archived: true},
		testLID: {Found: true, Pinned: true},
	}
	fields := chatFields(t, reader, testPN)
	assert.Equal(t, false, fields["Archived"])
	assert.Equal(t, true, fields["Pinned"])
}

func TestAddChatSettings_Muted(t *testing.T) {
	group := types.NewJID("120363000000000000", types.GroupServer)
	cases := map[int64]time.Time{
		0:          {},
		-1:         store.MutedForever,
		1798145118: time.Unix(1798145118, 0),
	}
	for expected, until := range cases {
		fields := chatFields(t, fakeSettings{group: {Found: true, MutedUntil: until}}, group)
		assert.EqualValues(t, expected, fields["MutedUntil"])
	}
}

func TestAddChatSettings_LeavesFieldsOutOnError(t *testing.T) {
	fields := chatFields(t, brokenSettings{}, testPN)
	assert.NotContains(t, fields, "Archived")
	assert.NotContains(t, fields, "MutedUntil")
}

func TestAddChatSettings_OmitsUnknownArchiveButKeepsOtherFields(t *testing.T) {
	reader := fakeSettings{testLID: {Found: true, Archived: true, Pinned: true}}
	unknown := func(_ context.Context, aliases []types.JID, raw bool) (*bool, error) {
		require.Equal(t, []types.JID{testLID, testPN}, aliases)
		require.True(t, raw)
		return nil, nil
	}
	items := addChatSettings(context.Background(), waLog.Noop, reader, testAltJID, unknown, []*storage.StoredChat{{Jid: testPN}})
	data, err := json.Marshal(items[0])
	require.NoError(t, err)
	require.NotContains(t, string(data), `"Archived"`)
	require.Contains(t, string(data), `"Pinned":true`)
}
