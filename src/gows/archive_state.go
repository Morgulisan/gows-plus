package gows

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// whatsmeow_chat_settings retains the boolean, but not the range that makes
// an archive conditional, nor the account's "Keep chats archived" setting.
type archiveRecord struct {
	Archived  bool
	ChangedMS int64
	Through   int64
}

type archiveState struct {
	Chats     map[string]archiveRecord
	Unarchive *bool
	SettingMS int64
	Complete  bool
}

type archiveCache struct {
	mu      sync.RWMutex
	state   archiveState
	pending *archiveState
}

func (g *GoWS) initArchives() error {
	g.archives = &archiveCache{}
	data, err := g.container.LoadArchiveCache(g.Context, g.GetOwnId())
	if err != nil {
		return err
	}
	if len(data) > 0 {
		var state archiveState
		if err := json.Unmarshal(data, &state); err != nil {
			return err
		}
		g.archives.state = state
	}
	return nil
}

// An existing linked device normally gets only deltas. Ask whatsmeow for one
// regular_low snapshot on upgrade when the archive cache or the chat index
// metadata has never seen one; a new pairing already gets it automatically.
// This collection contains settings, not message history or attachments.
func (g *GoWS) bootstrapAppState() {
	select {
	case <-g.Context.Done():
		return
	case <-time.After(5 * time.Second):
	}
	need := g.chatIndexNeedsBootstrap()
	if c := g.archives; c != nil {
		c.mu.RLock()
		need = need || !(c.state.Complete || c.pending != nil)
		c.mu.RUnlock()
	}
	if !need || !g.IsConnected() {
		return
	}
	version, _, err := g.Store.AppState.GetAppStateVersion(g.Context, string(appstate.WAPatchRegularLow))
	if err == nil && version > 0 {
		err = g.FetchAppState(g.Context, appstate.WAPatchRegularLow, true, false)
	}
	if err != nil {
		g.Log.Warnf("Could not refresh archive metadata: %v", err)
	}
}

func (s *archiveState) apply(event any) {
	switch e := event.(type) {
	case *events.Archive:
		if e.JID.IsEmpty() || e.Action == nil {
			return
		}
		if s.Chats == nil {
			s.Chats = make(map[string]archiveRecord)
		}
		id := e.JID.ToNonAD().String()
		if prev, ok := s.Chats[id]; ok && prev.ChangedMS > e.Timestamp.UnixMilli() {
			return
		}
		r := e.Action.GetMessageRange()
		through := max(r.GetLastMessageTimestamp(), r.GetLastSystemMessageTimestamp())
		if through <= 0 {
			through = e.Timestamp.Unix()
		}
		s.Chats[id] = archiveRecord{e.Action.GetArchived(), e.Timestamp.UnixMilli(), through}
	case *events.UnarchiveChatsSetting:
		if e.Action != nil && e.Action.UnarchiveChats != nil && e.Timestamp.UnixMilli() >= s.SettingMS {
			enabled := e.Action.GetUnarchiveChats()
			s.Unarchive, s.SettingMS = &enabled, e.Timestamp.UnixMilli()
		}
	}
}

// Called synchronously in event order. Stage full snapshots and persist once
// at completion, not once per chat. SendAppState can dispatch events from a
// different goroutine, so protect both snapshot replacement and delta writes.
func (g *GoWS) handleArchiveEvent(event any) {
	c := g.archives
	if c == nil {
		return
	}
	var full bool
	switch e := event.(type) {
	case *events.Archive:
		full = e.FromFullSync
	case *events.UnarchiveChatsSetting:
		full = e.FromFullSync
	case *events.AppStateSyncComplete:
		if e.Name != appstate.WAPatchRegularLow {
			return
		}
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if full {
		if c.pending == nil {
			c.pending = &archiveState{}
		}
		c.pending.apply(event)
		return
	}
	if _, ok := event.(*events.AppStateSyncComplete); ok {
		if c.pending == nil {
			c.pending = &archiveState{}
		}
		c.pending.Complete = true
		c.state, c.pending = *c.pending, nil
	} else {
		c.state.apply(event)
		if c.pending != nil {
			c.pending.apply(event)
		}
	}
	data, err := json.Marshal(c.state)
	if err == nil && !g.GetOwnId().IsEmpty() {
		err = g.container.SaveArchiveCache(g.Context, g.GetOwnId(), data)
	}
	if err != nil {
		g.Log.Warnf("Could not persist archive metadata: %v", err)
	}
}

// EffectiveArchive returns nil when a stale boolean cannot be verified. The
// archive index is independent of pin/mute settings, so check both aliases
// even if the first has an unrelated entry in whatsmeow_chat_settings.
func (g *GoWS) EffectiveArchive(ctx context.Context, aliases []types.JID, raw bool) (*bool, error) {
	if g.archives == nil {
		return &raw, nil
	}
	c := g.archives
	c.mu.RLock()
	var rec archiveRecord
	var found, legacyPN bool
	for i, jid := range aliases {
		if rec, found = c.state.Chats[jid.String()]; found {
			legacyPN = i > 0 && jid.Server == types.DefaultUserServer
			break
		}
	}
	auto := c.state.Unarchive
	c.mu.RUnlock()
	if !found {
		if raw {
			return nil, nil
		}
		return &raw, nil
	}
	if !rec.Archived {
		return &rec.Archived, nil
	}
	if auto == nil || *auto {
		if rec.Through <= 0 {
			return nil, nil
		}
		newer, err := g.container.HasIncomingAfter(ctx, aliases, rec.Through)
		if err != nil || (newer && auto == nil) {
			return nil, err
		}
		if newer {
			archived := false
			return &archived, nil
		}
	}
	if legacyPN {
		// Old builds could submit a PN-only archive for a LID conversation.
		// An echo on the obsolete index is not proof that the phone applied it.
		lidHistory, err := g.container.HasIncomingAfter(ctx, aliases[:1], 0)
		if err != nil || lidHistory {
			return nil, err
		}
	}
	return &rec.Archived, nil
}
