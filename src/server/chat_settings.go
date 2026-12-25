package server

import (
	"context"

	"github.com/devlikeapro/gows/gows"
	"github.com/devlikeapro/gows/storage"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// mutedForever is reported as MutedUntil for chats that are muted without an end
const mutedForever int64 = -1

// chatWithSettings adds the settings that whatsmeow already keeps
// from the app state (whatsmeow_chat_settings), so nothing extra is stored.
type chatWithSettings struct {
	*storage.StoredChat
	Archived bool
	Pinned   bool
	// MutedUntil is unix seconds, 0 - not muted, -1 - muted forever
	MutedUntil int64
}

type chatSettingsReader interface {
	GetChatSettings(ctx context.Context, chat types.JID) (types.LocalChatSettings, error)
}

type altJIDFunc func(ctx context.Context, jid types.JID) (types.JID, error)

func withChatSettings(ctx context.Context, cli *gows.GoWS, chats []*storage.StoredChat) []any {
	return addChatSettings(ctx, cli.Log, cli.Store.ChatSettings, cli.Store.GetAltJID, chats)
}

func addChatSettings(
	ctx context.Context,
	log waLog.Logger,
	reader chatSettingsReader,
	altJID altJIDFunc,
	chats []*storage.StoredChat,
) []any {
	result := make([]any, len(chats))
	for i, chat := range chats {
		settings, err := findChatSettings(ctx, reader, altJID, chat.Jid)
		if err != nil {
			// Leave the fields out instead of reporting wrong values
			log.Warnf("Failed to get chat settings for %s: %v", chat.Jid, err)
			result[i] = chat
			continue
		}
		result[i] = &chatWithSettings{
			StoredChat: chat,
			Archived:   settings.Archived,
			Pinned:     settings.Pinned,
			MutedUntil: toMutedUntil(settings),
		}
	}
	return result
}

// findChatSettings looks the chat up by both its LID and phone number,
// because the app state can refer to the chat by either of them.
func findChatSettings(ctx context.Context, reader chatSettingsReader, altJID altJIDFunc, jid types.JID) (types.LocalChatSettings, error) {
	jids := []types.JID{jid}
	if jid.Server == types.DefaultUserServer || jid.Server == types.HiddenUserServer {
		alt, err := altJID(ctx, jid)
		if err != nil {
			return types.LocalChatSettings{}, err
		}
		switch {
		case alt.IsEmpty():
		case alt.Server == types.HiddenUserServer:
			jids = []types.JID{alt, jid}
		default:
			jids = append(jids, alt)
		}
	}
	for _, candidate := range jids {
		settings, err := reader.GetChatSettings(ctx, candidate)
		if err != nil || settings.Found {
			return settings, err
		}
	}
	return types.LocalChatSettings{}, nil
}

func toMutedUntil(settings types.LocalChatSettings) int64 {
	switch {
	case settings.MutedUntil.IsZero():
		return 0
	case settings.MutedUntil.Equal(store.MutedForever):
		return mutedForever
	default:
		return settings.MutedUntil.Unix()
	}
}
