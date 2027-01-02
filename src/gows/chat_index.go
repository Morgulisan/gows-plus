package gows

import (
	"context"
	"fmt"
	"time"

	"github.com/devlikeapro/gows/storage/sqlstorage"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Phones migrate direct chats from PN to LID at different times and ignore a
// mutation written under the index they no longer (or not yet) use. The
// official clients write exactly one index: the one the phone uses. Learn it
// from app state mutations written by other devices.
//
// whatsmeow does not expose the originating device of a mutation, and
// SendAppState re-fetches the collection after sending, which dispatches our
// own mutation as a regular event. Own mutations are therefore fingerprinted
// (index JID, kind, action timestamp in ms) before sending and ignored when
// they come back, including in later full snapshots.

func directChat(jid types.JID) bool {
	return !jid.IsEmpty() && (jid.Server == types.DefaultUserServer || jid.Server == types.HiddenUserServer)
}

// chatIndexOf returns the chat index JID and kind of a per-chat app state event.
func chatIndexOf(event any) (types.JID, string, time.Time, bool) {
	var jid types.JID
	var kind string
	var ts time.Time
	switch e := event.(type) {
	case *events.Archive:
		jid, kind, ts = e.JID, appstate.IndexArchive, e.Timestamp
	case *events.Pin:
		jid, kind, ts = e.JID, appstate.IndexPin, e.Timestamp
	case *events.Mute:
		jid, kind, ts = e.JID, appstate.IndexMute, e.Timestamp
	case *events.MarkChatAsRead:
		jid, kind, ts = e.JID, appstate.IndexMarkChatAsRead, e.Timestamp
	case *events.ClearChat:
		jid, kind, ts = e.JID, appstate.IndexClearChat, e.Timestamp
	case *events.DeleteChat:
		jid, kind, ts = e.JID, appstate.IndexDeleteChat, e.Timestamp
	case *events.Star:
		jid, kind, ts = e.ChatJID, appstate.IndexStar, e.Timestamp
	case *events.DeleteForMe:
		jid, kind, ts = e.ChatJID, appstate.IndexDeleteMessageForMe, e.Timestamp
	case *events.LabelAssociationChat:
		jid, kind, ts = e.JID, appstate.IndexLabelAssociationChat, e.Timestamp
	default:
		return types.EmptyJID, "", time.Time{}, false
	}
	if !directChat(jid) || ts.IsZero() || ts.UnixMilli() <= 0 {
		return types.EmptyJID, "", time.Time{}, false
	}
	return jid.ToNonAD(), kind, ts, true
}

// mutationChatIndex mirrors chatIndexOf for an outgoing mutation index.
func mutationChatIndex(index []string) (types.JID, string, bool) {
	if len(index) < 2 {
		return types.EmptyJID, "", false
	}
	pos := 1
	if index[0] == appstate.IndexLabelAssociationChat {
		pos = 2
	}
	if len(index) <= pos {
		return types.EmptyJID, "", false
	}
	jid, err := types.ParseJID(index[pos])
	if err != nil || !directChat(jid) {
		return types.EmptyJID, "", false
	}
	return jid.ToNonAD(), index[0], true
}

func (g *GoWS) initChatIndexes() {
	if err := g.container.EnsureChatIndexTables(g.Context); err != nil {
		g.Log.Warnf("Could not prepare chat index metadata: %v", err)
		return
	}
	g.chatIndexes = true
}

// handleChatIndexEvent is called synchronously in event order.
func (g *GoWS) handleChatIndexEvent(event any) {
	if !g.chatIndexes {
		return
	}
	own := g.GetOwnId()
	if own.IsEmpty() {
		return
	}
	if e, ok := event.(*events.AppStateSyncComplete); ok {
		if e.Name == appstate.WAPatchRegularLow {
			if err := g.container.MarkChatIndexBootstrapped(g.Context, own, time.Now().UnixMilli()); err != nil {
				g.Log.Warnf("Could not persist chat index metadata: %v", err)
			}
		}
		return
	}
	jid, kind, ts, ok := chatIndexOf(event)
	if !ok {
		return
	}
	if err := g.container.ObserveChatIndex(g.Context, own, jid.String(), kind, ts.UnixMilli()); err != nil {
		g.Log.Warnf("Could not persist chat index metadata: %v", err)
	}
}

func (g *GoWS) chatIndexNeedsBootstrap() bool {
	if !g.chatIndexes || g.GetOwnId().IsEmpty() {
		return false
	}
	done, err := g.container.ChatIndexBootstrapped(g.Context, g.GetOwnId())
	if err != nil {
		g.Log.Warnf("Could not read chat index metadata: %v", err)
		return false
	}
	return !done
}

// SendOwnAppState fingerprints per-chat mutations before sending them, so the
// echo and later snapshots are never mistaken for the phone's index choice.
// Use it instead of SendAppState for any chat-scoped patch.
func (g *GoWS) SendOwnAppState(ctx context.Context, patch appstate.PatchInfo) error {
	patch, err := g.markOwnAppState(ctx, patch)
	if err != nil {
		return err
	}
	return g.SendAppState(ctx, patch)
}

// markOwnAppState pins the patch timestamp and stores one fingerprint per
// direct-chat mutation. It runs before sending, so the echo can never race it.
func (g *GoWS) markOwnAppState(ctx context.Context, patch appstate.PatchInfo) (appstate.PatchInfo, error) {
	if patch.Timestamp.IsZero() {
		// EncodePatch copies this value into every mutation's action timestamp.
		patch.Timestamp = time.Now()
	}
	if own := g.GetOwnId(); g.chatIndexes && !own.IsEmpty() {
		for _, m := range patch.Mutations {
			jid, kind, ok := mutationChatIndex(m.Index)
			if !ok {
				continue
			}
			if err := g.container.MarkOwnAppState(ctx, own, jid.String(), kind, patch.Timestamp.UnixMilli()); err != nil {
				return patch, fmt.Errorf("mark own app state: %w", err)
			}
		}
	}
	return patch, nil
}

// PreferredChatIndex returns the alias the phone used most recently for a
// direct chat. ok is false when unknown or ambiguous.
func (g *GoWS) PreferredChatIndex(ctx context.Context, aliases []types.JID) (types.JID, bool, error) {
	if g == nil || !g.chatIndexes || len(aliases) != 2 || g.GetOwnId().IsEmpty() {
		return types.EmptyJID, false, nil
	}
	rows, err := g.container.LoadChatIndexSeen(ctx, g.GetOwnId(), aliases)
	if err != nil {
		return types.EmptyJID, false, err
	}
	jid, ok := preferredIndex(aliases, rows)
	return jid, ok, nil
}

// preferredIndex picks the alias with the newest observed mutation. Builds
// before this change wrote the same mutation under both aliases with one
// shared timestamp; a phone never does that, so identical (kind, timestamp)
// pairs on both aliases are treated as our own and ignored.
func preferredIndex(aliases []types.JID, rows []sqlstorage.ChatIndexSeen) (types.JID, bool) {
	if len(aliases) != 2 || !directChat(aliases[0]) || !directChat(aliases[1]) || aliases[0].Server == aliases[1].Server {
		return types.EmptyJID, false
	}
	ids := [2]string{aliases[0].String(), aliases[1].String()}
	seen := [2]map[string]int64{{}, {}}
	for _, r := range rows {
		for i, id := range ids {
			if r.JID == id && r.Kind != sqlstorage.ChatIndexBootstrapKind {
				seen[i][r.Kind] = r.TsMS
			}
		}
	}
	var newest [2]int64
	for i := range ids {
		for kind, ts := range seen[i] {
			if other, ok := seen[1-i][kind]; ok && other == ts {
				continue
			}
			newest[i] = max(newest[i], ts)
		}
	}
	switch {
	case newest[0] > newest[1]:
		return aliases[0], true
	case newest[1] > newest[0]:
		return aliases[1], true
	}
	return types.EmptyJID, false
}
