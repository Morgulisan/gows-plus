package server

import (
	"context"
	"fmt"
	"time"

	"github.com/devlikeapro/gows/gows"
	"github.com/devlikeapro/gows/proto"
	"github.com/devlikeapro/gows/storage"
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

	// The app state action refers to the last message of the chat
	messages, err := cli.Storage.Messages.GetChatMessages(
		jid,
		storage.MessageFilter{},
		storage.Pagination{Limit: 1, Offset: 0},
		true,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch last message for %s: %w", jid, err)
	}

	var last *types.MessageInfo
	if len(messages) > 0 && messages[0] != nil {
		last = &messages[0].Info
	} else {
		cli.Log.Warnf("ArchiveChat: no messages found for %s", jid)
	}

	patch := gows.BuildChatArchive(jid, req.GetArchive(), last, time.Now())
	if err = cli.SendAppState(ctx, patch); err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}
