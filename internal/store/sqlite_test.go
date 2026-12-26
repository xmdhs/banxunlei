package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteStore(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()

	// kv_meta
	if err := st.SetMeta(ctx, "btn.installation_id", "abc123"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	v, ok, err := st.GetMeta(ctx, "btn.installation_id")
	if err != nil || !ok || v != "abc123" {
		t.Fatalf("GetMeta mismatch: v=%q ok=%v err=%v", v, ok, err)
	}

	now := time.Now().UnixMilli()
	id1, err := st.InsertBan(ctx, BanRecord{
		BanAt:      now,
		ExpireAt:   now + 3600_000,
		Reportable: true,
		PeerIP:     "203.0.113.1",
		PeerID:     "-XL0012-",
		Module:     "banxunlei.peer-id-blacklist",
		Rule:       "STARTS_WITH:-XL",
	})
	if err != nil || id1 <= 0 {
		t.Fatalf("InsertBan failed: id=%d err=%v", id1, err)
	}

	active, err := st.ListActiveBannedIPs(ctx, now)
	if err != nil || len(active) != 1 {
		t.Fatalf("ListActiveBannedIPs: active=%v err=%v", active, err)
	}

	reportable, err := st.ListReportableBansAfter(ctx, 0, 10)
	if err != nil || len(reportable) != 1 || reportable[0].ID != id1 {
		t.Fatalf("ListReportableBansAfter: %v err=%v", reportable, err)
	}

	if n, err := st.MarkUnbannedByIP(ctx, "203.0.113.1"); err != nil || n != 1 {
		t.Fatalf("MarkUnbannedByIP: n=%d err=%v", n, err)
	}
	active, err = st.ListActiveBannedIPs(ctx, now)
	if err != nil || len(active) != 0 {
		t.Fatalf("expected 0 active bans after unban, got %v", active)
	}

	// PCB state
	if err := st.UpsertPCBState(ctx, PCBState{
		Key:              "hash|1.2.3.4",
		TrackingUploaded: 4096,
		LastTimeSeen:     now - 10_000,
	}); err != nil {
		t.Fatalf("UpsertPCBState: %v", err)
	}
	gotPCB, found, err := st.GetPCBState(ctx, "hash|1.2.3.4")
	if err != nil || !found || gotPCB.TrackingUploaded != 4096 {
		t.Fatalf("GetPCBState: %+v found=%v err=%v", gotPCB, found, err)
	}
	if deleted, err := st.CleanupPCBStateBefore(ctx, now); err != nil || deleted != 1 {
		t.Fatalf("CleanupPCBStateBefore: deleted=%d err=%v", deleted, err)
	}
}

func TestSwarmTrackerLifecycle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "swarm.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	t1 := time.Now().UnixMilli() - 5000

	// First observation
	if err := st.UpsertSwarmObservation(ctx, SwarmObservation{
		TorrentIdentifier:  "tid-1",
		TorrentIsPrivate:   false,
		TorrentSize:        1048576,
		Downloader:         "dl-hash",
		DownloaderProgress: 0.5,
		PeerIP:             "1.1.1.1",
		PeerPort:           51413,
		PeerID:             "-qB4600-",
		PeerClientName:     "qBittorrent/4.6.0",
		PeerProgress:       0.2,
		PeerLastFlags:      "D U",
		Uploaded:           1000,
		Downloaded:         500,
		ObservedAt:         t1,
	}); err != nil {
		t.Fatalf("UpsertSwarmObservation #1: %v", err)
	}

	// Second observation with higher traffic
	t2 := t1 + 1000
	if err := st.UpsertSwarmObservation(ctx, SwarmObservation{
		TorrentIdentifier:  "tid-1",
		TorrentIsPrivate:   false,
		TorrentSize:        1048576,
		Downloader:         "dl-hash",
		DownloaderProgress: 0.6,
		PeerIP:             "1.1.1.1",
		PeerPort:           51413,
		PeerID:             "-qB4600-",
		PeerClientName:     "qBittorrent/4.6.0",
		PeerProgress:       0.3,
		PeerLastFlags:      "D U",
		Uploaded:           1600,
		Downloaded:         900,
		ObservedAt:         t2,
	}); err != nil {
		t.Fatalf("UpsertSwarmObservation #2: %v", err)
	}

	dirty, err := st.ListDirtySwarms(ctx, 10)
	if err != nil || len(dirty) != 1 {
		t.Fatalf("ListDirtySwarms: len=%d err=%v", len(dirty), err)
	}
	r := dirty[0]
	if r.ToPeerTraffic != 1600 || r.ToPeerTrafficOffset != 1600 || r.FromPeerTraffic != 900 || r.FromPeerTrafficOffset != 900 {
		t.Fatalf("unexpected traffic totals/offsets: %+v", r)
	}
	if r.FirstTimeSeen != t1 || r.LastTimeSeen != t2 {
		t.Fatalf("unexpected timestamps: first=%d last=%d", r.FirstTimeSeen, r.LastTimeSeen)
	}

	// Mark reported
	if err := st.MarkSwarmsReported(ctx, []SwarmAck{{
		ID:                    r.ID,
		ToPeerTrafficOffset:   r.ToPeerTrafficOffset,
		FromPeerTrafficOffset: r.FromPeerTrafficOffset,
		LastTimeSeen:          r.LastTimeSeen,
	}}); err != nil {
		t.Fatalf("MarkSwarmsReported: %v", err)
	}
	dirty, err = st.ListDirtySwarms(ctx, 10)
	if err != nil || len(dirty) != 0 {
		t.Fatalf("expected 0 dirty swarms after ack, got %d err=%v", len(dirty), err)
	}

	// Third observation simulates counter reset after peer reconnect (Uploaded drops from 1600 -> 250)
	t3 := t2 + 1000
	if err := st.UpsertSwarmObservation(ctx, SwarmObservation{
		TorrentIdentifier:  "tid-1",
		TorrentIsPrivate:   false,
		TorrentSize:        1048576,
		Downloader:         "dl-hash",
		DownloaderProgress: 0.7,
		PeerIP:             "1.1.1.1",
		PeerPort:           51413,
		PeerID:             "",
		PeerClientName:     "",
		PeerProgress:       0.35,
		PeerLastFlags:      "",
		Uploaded:           250,
		Downloaded:         100,
		ObservedAt:         t3,
	}); err != nil {
		t.Fatalf("UpsertSwarmObservation #3: %v", err)
	}
	dirty, err = st.ListDirtySwarms(ctx, 10)
	if err != nil || len(dirty) != 1 {
		t.Fatalf("ListDirtySwarms after reconnect: len=%d err=%v", len(dirty), err)
	}
	r = dirty[0]
	if r.ToPeerTraffic != 1850 || r.ToPeerTrafficOffset != 250 || r.FromPeerTraffic != 1000 || r.FromPeerTrafficOffset != 100 {
		t.Fatalf("unexpected traffic after reconnect reset: %+v", r)
	}
	if r.PeerID != "-qB4600-" || r.PeerClientName != "qBittorrent/4.6.0" {
		t.Fatalf("expected preserved peer identity on blank update, got %+v", r)
	}

	if deleted, err := st.CleanupSwarmBefore(ctx, t3+1); err != nil || deleted != 1 {
		t.Fatalf("CleanupSwarmBefore: deleted=%d err=%v", deleted, err)
	}
}

func TestSwarmBatchAndBanHistoryCleanup(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "cleanup.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UnixMilli()
	old := now - 100*24*time.Hour.Milliseconds()

	// Batch upsert 2 peers in a single transaction
	if err := st.UpsertSwarmObservations(ctx, []SwarmObservation{
		{TorrentIdentifier: "t1", Downloader: "dl", PeerIP: "1.1.1.1", PeerPort: 1001, PeerID: "-qB-", Uploaded: 100, Downloaded: 50, ObservedAt: now},
		{TorrentIdentifier: "t1", Downloader: "dl", PeerIP: "8.8.8.8", PeerPort: 1002, PeerID: "-TR-", Uploaded: 200, Downloaded: 80, ObservedAt: now},
	}); err != nil {
		t.Fatalf("UpsertSwarmObservations: %v", err)
	}
	dirty, err := st.ListDirtySwarms(ctx, 10)
	if err != nil || len(dirty) != 2 {
		t.Fatalf("expected 2 dirty swarms from batch upsert, got %d err=%v", len(dirty), err)
	}

	// 1. Old, expired, reported -> should be deleted
	idOldReported, err := st.InsertBan(ctx, BanRecord{
		BanAt: old, ExpireAt: old + 3600_000, Reportable: true, PeerIP: "1.1.1.1",
	})
	if err != nil {
		t.Fatalf("InsertBan #1: %v", err)
	}
	// 2. Old, expired, NOT yet reported (id > cursor) -> must be preserved
	_, err = st.InsertBan(ctx, BanRecord{
		BanAt: old, ExpireAt: old + 3600_000, Reportable: true, PeerIP: "1.1.1.2",
	})
	if err != nil {
		t.Fatalf("InsertBan #2: %v", err)
	}
	// 3. Old, still active (expire_at > now) -> must be preserved
	_, err = st.InsertBan(ctx, BanRecord{
		BanAt: old, ExpireAt: now + 3600_000, Reportable: false, PeerIP: "1.1.1.3",
	})
	if err != nil {
		t.Fatalf("InsertBan #3: %v", err)
	}
	// 4. Old, expired, non-reportable -> should be deleted
	_, err = st.InsertBan(ctx, BanRecord{
		BanAt: old, ExpireAt: old + 3600_000, Reportable: false, PeerIP: "1.1.1.4",
	})
	if err != nil {
		t.Fatalf("InsertBan #4: %v", err)
	}

	cutoff := now - 90*24*time.Hour.Milliseconds()
	deleted, err := st.CleanupBanHistoryBefore(ctx, cutoff, now, idOldReported)
	if err != nil || deleted != 2 {
		t.Fatalf("CleanupBanHistoryBefore: deleted=%d (want 2) err=%v", deleted, err)
	}
	st.IncrementalVacuum(ctx)

	_, total, err := st.QueryBans(ctx, false, "", 1, 20, now)
	if err != nil || total != 2 {
		t.Fatalf("expected 2 remaining bans, got total=%d err=%v", total, err)
	}
}

func TestLegacyReportingMigration(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	open := func() *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	st := open()
	add := func(ip string, private bool) {
		t.Helper()
		_, err := st.InsertBan(ctx, BanRecord{PeerIP: ip, ExpireAt: time.Now().Add(time.Hour).UnixMilli(), Reportable: true, TorrentIsPrivate: private})
		if err != nil {
			t.Fatal(err)
		}
		if err = st.UpsertSwarmObservation(ctx, SwarmObservation{PeerIP: ip, TorrentIsPrivate: private, Downloader: "dl", Uploaded: 100}); err != nil {
			t.Fatal(err)
		}
	}
	add("192.0.2.1", false)
	if _, err := st.db.Exec(`DELETE FROM kv_meta WHERE key='btn.consent.v1'`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	add("192.0.2.2", true)
	add("192.0.2.3", false)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	defer st.Close()
	active, err := st.ActiveBans(ctx, time.Now().UnixMilli())
	if err != nil || len(active) != 3 {
		t.Fatalf("迁移不应删除封禁: %v %v", active, err)
	}
	for allowPrivate, want := range map[bool]int{false: 1, true: 2} {
		bans, err := st.ReportableBans(ctx, 0, 10, allowPrivate)
		if err != nil || len(bans) != want {
			t.Fatalf("封禁上报范围错误: %v %v", bans, err)
		}
		swarm, err := st.PendingSwarms(ctx, 10, allowPrivate)
		if err != nil || len(swarm) != want {
			t.Fatalf("Swarm 上报范围错误: %v %v", swarm, err)
		}
		for _, row := range bans {
			if row.PeerIP == "192.0.2.1" {
				t.Fatal("旧版封禁不应上报")
			}
		}
		for _, row := range swarm {
			if row.PeerIP == "192.0.2.1" {
				t.Fatal("旧版 Swarm 不应上报")
			}
		}
	}
}
