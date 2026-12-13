package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPresenceTransitionsResetAndExpiration(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	u, err := store.CreateUser("mike", "mike@test.local", "mike", "secret123", "GT")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// 1. Entering PLAYING stores title & room; transitioning back to ONLINE clears both
	pr, err := store.UpsertPresence(u.ID, "PLAYING", "0100152000022000", "0100152000022000", "{}", 42, "MK8D Room")
	if err != nil || pr.State != "PLAYING" || pr.TitleID != "0100152000022000" || pr.RoomID != 42 {
		t.Fatalf("unexpected PLAYING presence: err=%v pr=%+v", err, pr)
	}

	pr, err = store.UpsertPresence(u.ID, "ONLINE", "", "", "{}", 0, "")
	if err != nil || pr.State != "ONLINE" || pr.TitleID != "" || pr.PresenceGroupID != "" || pr.RoomID != 0 || pr.RoomInfo != "" {
		t.Fatalf("transition PLAYING -> ONLINE must clear stale game/room, got err=%v pr=%+v", err, pr)
	}

	// 2. ResetAllPresenceOffline clears persisted online/playing state on startup
	_, _ = store.UpsertPresence(u.ID, "PLAYING", "01006a800016e000", "01006a800016e000", "{}", 7, "SSBU")
	if err := store.ResetAllPresenceOffline(); err != nil {
		t.Fatalf("ResetAllPresenceOffline: %v", err)
	}
	pr, err = store.GetPresence(u.ID)
	if err != nil || pr.State != "OFFLINE" || pr.TitleID != "" || pr.RoomID != 0 {
		t.Fatalf("expected clean OFFLINE after reset, got err=%v pr=%+v", err, pr)
	}

	// 3. Stale ONLINE expires automatically to OFFLINE and notifies SSE subscribers
	store.SetPresenceTTL(1 * time.Second)
	sub := store.SubscribePresence()
	defer store.UnsubscribePresence(sub)

	_, _ = store.UpsertPresence(u.ID, "ONLINE", "", "", "{}", 0, "")
	// Drain initial ONLINE broadcast
	select {
	case <-sub:
	case <-time.After(time.Second):
		t.Fatalf("expected ONLINE broadcast")
	}

	// Backdate last_seen by 5 seconds to simulate inactivity without waiting
	if _, err := store.sqlDB.Exec(`UPDATE presence SET last_seen=? WHERE user_id=?`, time.Now().Add(-5*time.Second).Unix(), u.ID); err != nil {
		t.Fatalf("backdate last_seen: %v", err)
	}

	// Active NEX session should prevent expiration while connected
	store.BeginGameSession(u.ID)
	pr, err = store.GetPresence(u.ID)
	if err != nil || pr.State != "ONLINE" {
		t.Fatalf("active game session should prevent expiration, got err=%v pr=%+v", err, pr)
	}

	// Once active game session ends, stale presence expires cleanly to OFFLINE + broadcasts
	store.EndGameSession(u.ID)
	pr, err = store.GetPresence(u.ID)
	if err != nil || pr.State != "OFFLINE" || pr.TitleID != "" || pr.RoomID != 0 {
		t.Fatalf("expected stale presence to expire to OFFLINE, got err=%v pr=%+v", err, pr)
	}

	select {
	case ev := <-sub:
		if ev.State != "OFFLINE" || ev.UserID != u.ID {
			t.Fatalf("expected OFFLINE broadcast for user %d, got %+v", u.ID, ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("expected OFFLINE broadcast on expiration")
	}
}
