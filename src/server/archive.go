package server

import (
	"context"
	"fmt"
	"time"

	"github.com/devlikeapro/gows/gows"
	"github.com/devlikeapro/gows/proto"
	"github.com/devlikeapro/gows/storage"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
)

// ArchiveChat archives or unarchives a chat via app state patch
func (s *Server) ArchiveChat(ctx context.Context, req *__.ChatArchiveRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}

	patch, err := archivePatch(ctx, cli.Storage.Messages, cli.Store.GetAltJID, cli.PreferredChatIndex, jid, req.GetArchive(), time.Now())
	if err != nil {
		return nil, err
	}
	if err = cli.SendOwnAppState(ctx, patch); err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

// preferredIndexFunc returns the alias the phone last used for a direct chat.
type preferredIndexFunc func(ctx context.Context, aliases []types.JID) (types.JID, bool, error)

// Phones migrate chats from PN to LID at different times and ignore a mutation
// under the index they do not use. Like the official clients, write a single
// index when the phone's choice is known (learned from its own app state
// mutations). Only when it is unknown, write the action under every known
// alias of a direct chat. The message range key always uses the same JID as
// its index. BuildArchive uses the supplied JID verbatim for both the archive
// and the implicit unpin action.
func archivePatch(ctx context.Context, messages storage.MessageStorage, alt altJIDFunc, preferred preferredIndexFunc, jid types.JID, archive bool, now time.Time) (appstate.PatchInfo, error) {
	aliases, err := chatAliases(ctx, alt, jid.ToNonAD())
	if err != nil {
		return appstate.PatchInfo{}, fmt.Errorf("resolve archive chat: %w", err)
	}
	jids := aliases
	if len(aliases) > 1 && preferred != nil {
		choice, ok, err := preferred(ctx, aliases)
		if err != nil {
			return appstate.PatchInfo{}, fmt.Errorf("resolve archive index: %w", err)
		}
		if ok {
			jids = []types.JID{choice}
		}
	}
	target := jids[0]
	// SQL storage already filters is_real and orders the merged history by
	// timestamp. Groups and unmapped IDs must not trigger a reverse PN lookup.
	latest, err := messages.GetChatMessages(target, storage.MessageFilter{}, storage.Pagination{Limit: 1}, len(aliases) > 1)
	if err != nil {
		return appstate.PatchInfo{}, fmt.Errorf("fetch archive message: %w", err)
	}
	var last *types.MessageInfo
	if len(latest) > 0 && latest[0] != nil && latest[0].Message != nil {
		last = &latest[0].Info
	}
	patch := gows.BuildChatArchive(target, archive, last, now)
	for _, alias := range jids[1:] {
		patch.Mutations = append(patch.Mutations, gows.BuildChatArchive(alias, archive, last, now).Mutations...)
	}
	return patch, nil
}
