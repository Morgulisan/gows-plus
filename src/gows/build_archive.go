package gows

import (
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// BuildChatArchive builds an app state patch that archives or unarchives a chat.
// Archiving also unpins the chat, the same way the official clients do.
// "now" is used as the last message timestamp when the chat has no known messages.
func BuildChatArchive(jid types.JID, archive bool, last *types.MessageInfo, now time.Time) appstate.PatchInfo {
	if last == nil {
		return appstate.BuildArchive(jid, archive, now, nil)
	}
	key := &waCommon.MessageKey{
		RemoteJID: proto.String(jid.String()),
		FromMe:    proto.Bool(last.IsFromMe),
		ID:        proto.String(last.ID),
	}
	if last.IsGroup {
		key.Participant = proto.String(last.Sender.ToNonAD().String())
	}
	return appstate.BuildArchive(jid, archive, last.Timestamp, key)
}
