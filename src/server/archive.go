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

	patch, err := archivePatch(ctx, cli.Storage.Messages, cli.Store.GetAltJID, jid, req.GetArchive(), time.Now())
	if err != nil {
		return nil, err
	}
	if err = cli.SendAppState(ctx, patch); err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

// Phones migrate chats from PN to LID at different times, so the preferred
// index alone is not reliable: a chat still keyed by PN on the phone ignores a
// LID-only mutation (and vice versa). Write the action under every known alias
// of a direct chat; the message range key uses the same JID as its index.
// BuildArchive uses the supplied JID verbatim for both the archive and the
// implicit unpin action.
func archivePatch(ctx context.Context, messages storage.MessageStorage, alt altJIDFunc, jid types.JID, archive bool, now time.Time) (appstate.PatchInfo, error) {
	jids, err := chatAliases(ctx, alt, jid.ToNonAD())
	if err != nil {
		return appstate.PatchInfo{}, fmt.Errorf("resolve archive chat: %w", err)
	}
	target := jids[0]
	// SQL storage already filters is_real and orders the merged history by
	// timestamp. Groups and unmapped IDs must not trigger a reverse PN lookup.
	latest, err := messages.GetChatMessages(target, storage.MessageFilter{}, storage.Pagination{Limit: 1}, len(jids) > 1)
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
