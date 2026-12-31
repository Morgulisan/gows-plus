package gows

import (
	"testing"

	"github.com/devlikeapro/gows/storage"
	"github.com/devlikeapro/gows/storage/noop"
	"github.com/stretchr/testify/require"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type quoteStorage struct {
	*noop.MessageStorage
	original *storage.StoredMessage
	err      error
}

func (s *quoteStorage) GetMessageWithRetries(id types.MessageID) (*storage.StoredMessage, error) {
	if id != "KEY" {
		return nil, storage.ErrNotFound
	}
	return s.original, s.err
}

func TestReplyToLIDDocument(t *testing.T) {
	lid := types.JID{User: "404", Server: types.HiddenUserServer, Device: 7}
	original := &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Mimetype: proto.String("application/pdf")}, MessageContextInfo: &waE2E.MessageContextInfo{}}
	s := &quoteStorage{original: &storage.StoredMessage{Message: &events.Message{
		Info: types.MessageInfo{ID: "KEY", MessageSource: types.MessageSource{Chat: lid.ToNonAD(), Sender: lid}}, Message: original,
	}}}
	g := &GoWS{Storage: &storage.Storage{Messages: s}}
	ctx, err := g.PopulateContextInfoWithReply(nil, "KEY")
	require.NoError(t, err)
	require.Equal(t, "KEY", ctx.GetStanzaID())
	require.Equal(t, "404@lid", ctx.GetParticipant())
	require.Equal(t, "application/pdf", ctx.GetQuotedMessage().GetDocumentMessage().GetMimetype())
	require.Nil(t, ctx.QuotedMessage.MessageContextInfo)
	require.NotNil(t, original.MessageContextInfo)
	_, err = g.PopulateContextInfoWithReply(nil, "missing")
	require.ErrorIs(t, err, storage.ErrNotFound)
	s.original.Message.Message = nil
	_, err = g.PopulateContextInfoWithReply(nil, "KEY")
	require.ErrorContains(t, err, "incomplete")
}
