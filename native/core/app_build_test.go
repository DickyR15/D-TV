package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeBuildAuthorization(t *testing.T) {
	for _, source := range []string{sourceHongguo, sourceHanxiaoquan, sourceGuipian, sourceFourKVM, sourceKKYS, sourceDuoduo, sourceHuangju, sourceHuangguoVideo, sourceHuangguoAI, sourceCloudFront, sourceDSD, sourceChaoliu, "unknown"} {
		allowed := nativeSourceAvailable(source)
		for _, action := range []string{"catalog", "cached", "sourceStatus", "sourceJob", "cancelSourceJob", "detail", "followCheck", "cover", "prepareCover", "resolve", "enqueueDownloads", "localPlayback"} {
			input := nativeInput{Action: action, Source: source, Drama: nativeDrama{ID: source + ":123", Source: source}}
			err := nativeAuthorizeInput(input)
			actionAllowed := allowed
			if source == sourceHongguo {
				// The JS module replaced native Hongguo: cover cache
				// reuse, existing-download local playback, and the
				// detail/seasons stage-switch fallback (Chen
				// 2026-12-25, JS detail rejected with empty body /
				// HTTP 444) remain native. Search and playback stay
				// on the JS module.
				actionAllowed = allowed &&
					(action == "cover" || action == "prepareCover" || action == "localPlayback" || action == "detail") // resolve needs exact chapter, covered below
			}
			if (err == nil) != actionAllowed {
				t.Fatalf("%s %s: allowed=%v, error=%v", action, source, actionAllowed, err)
			}
		}
	}
	// Hongguo detail/seasons/resolve native stage-switch fallback is
	// authorized for an exact drama identity (resolve joined
	// 2026-12-25: JS play HTTP_444 while native SDK detail loads).
	if err := nativeAuthorizeInput(nativeInput{Action: "seasons", Drama: nativeDrama{ID: sourceHongguo + ":123", Source: sourceHongguo}}); err != nil {
		t.Fatalf("hongguo native seasons fallback rejected: %v", err)
	}
	if err := nativeAuthorizeInput(nativeInput{Action: "detail", Drama: nativeDrama{ID: sourceHongguo + ":123", Source: sourceHongguo}}); err != nil {
		t.Fatalf("hongguo native detail fallback rejected: %v", err)
	}
	if err := nativeAuthorizeInput(nativeInput{Action: "resolve", Drama: nativeDrama{ID: sourceHongguo + ":123", Source: sourceHongguo}, Chapter: Chapter{ID: sourceHongguo + ":123:456", Source: sourceHongguo, VideoURL: "hongguo-cenc://456"}}); err != nil {
		t.Fatalf("hongguo native resolve fallback rejected: %v", err)
	}
	for _, action := range []string{"preload", "prepareHandoff", "enqueueDownloads"} {
		if !errors.Is(nativeAuthorizeInput(nativeInput{Action: action, Drama: nativeDrama{ID: sourceHongguo + ":123", Source: sourceHongguo}, Chapter: Chapter{ID: sourceHongguo + ":123:456", Source: sourceHongguo}}), errNativeBuildSource) {
			t.Fatalf("hongguo native %s must stay retired", action)
		}
	}
	if nativePrimarySource(sourceGuipian) || !retiredCatalogSource(sourceGuipian) {
		t.Fatal("Guipian must be retired: no primary entry, formal retired error")
	}
	if nativePrimarySource(sourceJisu) || !retiredCatalogSource(sourceJisu) ||
		isManifestPresetSource(sourceJisu) {
		t.Fatal("Jisuzhuiju must be retired: no primary/preset entry, formal retired error")
	}
	if _, ok := pureCorePresetByID(sourceJisu); ok {
		t.Fatal("Jisuzhuiju preset must not be bundled")
	}
	for _, source := range []string{sourceDDYS, sourceCZ, sourceJuchangTV, sourceKubo, source91Porna, sourceHuangdou} {
		if nativePrimarySource(source) || !retiredCatalogSource(source) {
			t.Fatalf("%s must be retired: no primary entry, formal retired error", source)
		}
		if genericSeriesSeasonSource(source) || tmdbCastEligibleSource(source) {
			t.Fatalf("%s must not keep season/TMDB dispatch", source)
		}
	}
	for _, source := range []string{sourceHongguo, sourceHanxiaoquan, sourceDuoduo, sourceHuangju} {
		allowed := nativeSourceAvailable(source)
		err := nativeAuthorizeInput(nativeInput{Action: "cast", Command: "play",
			Drama:   nativeDrama{ID: source + ":123", Source: source},
			Chapter: Chapter{ID: "episode-1", Source: source}})
		castAllowed := allowed && source != sourceHongguo
		if (err == nil) != castAllowed {
			t.Fatalf("DLNA cast authorization for %s: allowed=%v, error=%v", source, castAllowed, err)
		}
	}
	if err := nativeAuthorizeInput(nativeInput{Action: "cast", Command: "discover"}); err != nil {
		t.Fatalf("device discovery should not require a source: %v", err)
	}
	for _, input := range []nativeInput{
		{Action: "cast", Command: "play", Drama: nativeDrama{ID: "huangju:123", Source: sourceHongguo}, Chapter: Chapter{ID: "episode-1", Source: sourceHongguo}},
		{Action: "resolve", Drama: nativeDrama{ID: "huangju:123", Source: sourceHongguo}},
		{Action: "resolve", Drama: nativeDrama{ID: "hongguo:123", Source: sourceHongguo}, Chapter: Chapter{Source: sourceHuangju}},
		{Action: "resolve", Drama: nativeDrama{ID: "hongguo:123", Source: sourceHongguo}, Chapter: Chapter{ID: "huangju:123:1"}},
	} {
		if !errors.Is(nativeAuthorizeInput(input), errNativeBuildSource) {
			t.Fatal("mismatched source passed native authorization")
		}
	}
	manager := downloadTestManager(t)
	input := downloadTestInput(1)
	input.Entries[0].Chapter.Source = sourceHuangju
	if _, err := manager.enqueue(input); !errors.Is(err, errNativeBuildSource) {
		t.Fatalf("mismatched download source accepted: %v", err)
	}
}

func TestNativeBuildPreservesForeignDownloadRecordsAndRestrictsScheduling(t *testing.T) {
	manager := downloadTestManager(t)
	records := []*nativeDownloadRecord{}
	for index, source := range []string{sourceHongguo, sourceHuangju, sourceHuangguoVideo, sourceHuangguoAI, sourceCloudFront, sourceDSD, sourceHanxiaoquan, "guipian", sourceDuoduo} {
		drama := nativeDrama{ID: source + ":123", Source: source, Title: "合成下载"}
		record := &nativeDownloadRecord{nativeDownloadJob: nativeDownloadJob{
			ID: nativeDownloadID(drama.ID, 1), Drama: drama, Index: 1,
			Chapter: Chapter{ID: "1", Source: source, CurrentEpisode: json.RawMessage("1")}, State: "queued", Created: int64(index),
		}}
		records = append(records, record)
	}
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manager.root, "index.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	reopened := newNativeDownloads(manager.engine)
	t.Cleanup(reopened.close)
	jobs, err := reopened.snapshot()
	expected := 3
	if buildAllSources == "true" {
		expected = 9
	}
	if err != nil || len(jobs) != expected {
		t.Fatalf("wrong visible downloads: %v, %v", jobs, err)
	}
	if len(reopened.jobs) != len(records) {
		t.Fatal("changing edition discarded saved downloads")
	}
	started := make(chan string, 4)
	reopened.resolve = func(ctx context.Context, job nativeDownloadJob) (providerMedia, error) {
		started <- job.Drama.Source
		<-ctx.Done()
		return providerMedia{}, ctx.Err()
	}
	if err := reopened.control("", "resumeAll"); err != nil {
		t.Fatal(err)
	}
	// The native downloader has two workers in both editions. The standard
	// edition may schedule any two of its three permitted primary sources.
	workers := 2
	seen := map[string]bool{}
	for index := 0; index < workers; index++ {
		select {
		case source := <-started:
			seen[source] = true
		case <-time.After(5 * time.Second):
			t.Fatal("allowed download did not start")
		}
	}
	expectedSecondSource := sourceHanxiaoquan
	if buildAllSources == "true" {
		expectedSecondSource = sourceHuangju
	}
	if !seen[sourceHongguo] || !seen[expectedSecondSource] {
		t.Fatalf("wrong sources scheduled: %v", seen)
	}
	if buildAllSources != "true" {
		reopened.mu.Lock()
		activeIDs := make([]string, 0, len(reopened.active))
		for id := range reopened.active {
			activeIDs = append(activeIDs, id)
		}
		reopened.mu.Unlock()
		if len(activeIDs) != 2 {
			t.Fatalf("expected two permitted downloads to be active, got %d", len(activeIDs))
		}
		for _, id := range activeIDs {
			job := reopened.jobs[id]
			if job == nil || !nativePrimarySource(job.Drama.Source) {
				t.Fatalf("restricted foreign-source task was scheduled: %s", id)
			}
		}
		for _, record := range records {
			if nativePrimarySource(record.Drama.Source) {
				continue
			}
			if err := reopened.control(record.ID, "remove"); !errors.Is(err, errNativeBuildSource) {
				t.Fatalf("foreign task could be removed: %v", err)
			}
			if _, _, err := reopened.localPlan(record.Drama.ID, 1); !errors.Is(err, errNativeBuildSource) {
				t.Fatalf("foreign task could be played: %v", err)
			}
		}
	}
	if err := reopened.control("", "pauseAll"); err != nil {
		t.Fatal(err)
	}
	reopened.close()
	if buildAllSources != "true" {
		for _, original := range records[1:] {
			if reopened.jobs[original.ID] == nil {
				t.Fatal("hidden download was removed during bulk operations")
			}
		}
		stored, err := os.ReadFile(filepath.Join(reopened.root, "index.json"))
		if err != nil {
			t.Fatal(err)
		}
		var saved []nativeDownloadRecord
		if err := json.Unmarshal(stored, &saved); err != nil || len(saved) != len(records) {
			t.Fatalf("saved hidden downloads lost: %v", err)
		}
	}
	if buildAllSources == "true" {
		if job := reopened.jobs[nativeDownloadID(sourceDSD+":123", 1)]; job == nil {
			t.Fatal("DSD download was lost during bulk operations")
		}
	}
}
