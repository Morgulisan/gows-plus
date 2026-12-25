package server

import (
	"context"
	"fmt"

	"github.com/devlikeapro/gows/proto"
	"go.mau.fi/whatsmeow/types"
)

// GetContactAbout asks WhatsApp for the "about" text of a contact, nothing is stored
func (s *Server) GetContactAbout(ctx context.Context, req *__.EntityByIdRequest) (*__.OptionalString, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetId())
	if err != nil {
		return nil, fmt.Errorf("error parsing jid %v: %w", req.GetId(), err)
	}
	users, err := cli.GetUserInfo(ctx, []types.JID{jid})
	if err != nil {
		return nil, fmt.Errorf("error getting user info %v: %w", jid, err)
	}
	// Only one user is requested, the response can use its other id
	for _, user := range users {
		return &__.OptionalString{Value: user.Status}, nil
	}
	return nil, fmt.Errorf("no user info for %v", jid)
}
