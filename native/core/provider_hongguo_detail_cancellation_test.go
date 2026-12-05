package core

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestHongguoAppDetailCancelledCacheRead(t *testing.T) {
	const seriesID = "7681903520873729048"
	const videoID = "7681903520873729049"
	d := sourceFixtureDownloader(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("cancelled detail request must not reach transport")
		return nil, nil
	})
	client := d.hongguoClient()
	client.mu.Lock()
	client.details[seriesID] = hongguoDetailEntry{
		Drama: Drama{ID: providerDramaID(sourceHongguo, seriesID), Source: sourceHongguo, SourceID: seriesID, Title: "Fixture"},
		Chapters: []Chapter{{ID: providerChapterID(sourceHongguo, seriesID, videoID), Source: sourceHongguo, CurrentEpisode: rawEpisode(1)}},
		ExpiresAt: time.Now().Add(time.Minute),
	}
	client.mu.Unlock()
	if entry, err := d.hongguoAppDetail(context.Background(), seriesID); err != nil || entry.Drama.SourceID != seriesID {
		t.Fatal("valid cached detail unavailable", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if entry, err := d.hongguoAppDetail(ctx, seriesID); !errors.Is(err, context.Canceled) || entry.Drama.ID != "" || len(entry.Chapters) != 0 {
		t.Fatal("cancelled detail request returned cached data", err)
	}
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if _, err := d.hongguoAppDetail(expired, seriesID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("expired detail deadline not preserved", err)
	}
}
