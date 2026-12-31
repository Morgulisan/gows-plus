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

// Omit unknown archive state rather than treating an old boolean as proof.
type chatWithSettings struct {
	*storage.StoredChat
	Archived *bool `json:"Archived,omitempty"`
	Pinned   bool
	// MutedUntil is unix seconds, 0 - not muted, -1 - muted forever
	MutedUntil int64
}

type chatSettingsReader interface {
	GetChatSettings(ctx context.Context, chat types.JID) (types.LocalChatSettings, error)
}

type altJIDFunc func(ctx context.Context, jid types.JID) (types.JID, error)

func withChatSettings(ctx context.Context, cli *gows.GoWS, chats []*storage.StoredChat) []any {
	return addChatSettings(ctx, cli.Log, cli.Store.ChatSettings, cli.Store.GetAltJID, cli.EffectiveArchive, chats)
}

func addChatSettings(
	ctx context.Context,
	log waLog.Logger,
	reader chatSettingsReader,
	altJID altJIDFunc,
	archive func(context.Context, []types.JID, bool) (*bool, error),
	chats []*storage.StoredChat,
) []any {
	result := make([]any, len(chats))
	for i, chat := range chats {
		jids, err := chatAliases(ctx, altJID, chat.Jid)
		var settings types.LocalChatSettings
		if err == nil {
			settings, err = findChatSettings(ctx, reader, jids)
		}
		if err != nil {
			// Leave the fields out instead of reporting wrong values
			log.Warnf("Failed to get chat settings for %s: %v", chat.Jid, err)
			result[i] = chat
			continue
		}
		archived, err := archive(ctx, jids, settings.Archived)
		if err != nil {
			log.Warnf("Failed to check archive range for %s: %v", chat.Jid, err)
			archived = nil
		}
		result[i] = &chatWithSettings{
			StoredChat: chat,
			Archived:   archived,
			Pinned:     settings.Pinned,
			MutedUntil: toMutedUntil(settings),
		}
	}
	return result
}

// chatAliases returns the authoritative LID first and the legacy PN second.
func chatAliases(ctx context.Context, altJID altJIDFunc, jid types.JID) ([]types.JID, error) {
	jids := []types.JID{jid}
	if jid.Server == types.DefaultUserServer || jid.Server == types.HiddenUserServer {
		alt, err := altJID(ctx, jid)
		if err != nil {
			return nil, err
		}
		switch {
		case alt.IsEmpty():
		case jid.Server == types.DefaultUserServer && alt.Server == types.HiddenUserServer:
			jids = []types.JID{alt, jid}
		case jid.Server == types.HiddenUserServer && alt.Server == types.DefaultUserServer:
			jids = append(jids, alt)
		}
	}
	return jids, nil
}

func findChatSettings(ctx context.Context, reader chatSettingsReader, jids []types.JID) (types.LocalChatSettings, error) {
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
