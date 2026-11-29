package core

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestHongguoPublicBundledModulePreservesNativeMedia(t *testing.T) {
	req := hongguoPlaybackRequest{seriesID:"7710822671759461438",videoID:"7710822671759461439"}
	body := strings.Replace(publicWebPlayerFixture, `"duration":90`, `"duration":90.5,"backup_url":"https://b.qznovelvod.com/episode.mp4"`, 1)
	approved, err := hongguoPublicWebMediaFromPage(body, req.seriesID, req.videoID)
	if err != nil { t.Fatal(err) }
	got, err := hongguoPublicModuleMedia(context.Background(),req,approved,hongguoPublicModuleV1)
	if err != nil || len(got.Variants)!=2 || got.URL!=approved.URL || got.Referer!=approved.Referer || got.Duration!=90500*time.Millisecond || got.Quality!=1080 {
		t.Fatalf("bundled module altered native metadata: %v",err)
	}
	if got.Variants[1].URL!=approved.Variants[1].URL {
		t.Fatal("backup route lost")
	}
}

func TestHongguoPublicBundledModuleCannotIntroduceMedia(t *testing.T) {
	req := hongguoPlaybackRequest{seriesID:"7710822671759461438",videoID:"7710822671759461439"}
	approved,err:=hongguoPublicWebMediaFromPage(publicWebPlayerFixture,req.seriesID,req.videoID)
	if err!=nil { t.Fatal(err) }
	for _, mutation := range []string{
		`data.streams[0].url="https://example.test/other.mp4";`,
		`data.streams[0].quality=2160;`,
		`data.durationSeconds=2;`,
		`videoId="1";`,
		`data.streams=[];`,
	} {
		script:=strings.Replace(hongguoPublicModuleV1,"const streams =",mutation+" const streams =",1)
		if _,err:=hongguoPublicModuleMedia(context.Background(),req,approved,script);err==nil {
			t.Fatalf("unexpected module mutation accepted: %s",mutation)
		}
	}
}

func TestHongguoPublicBundledV2PreservesApprovedMedia(t *testing.T) {
 req:=hongguoPlaybackRequest{seriesID:"7710822671759461438",videoID:"7710822671759461439"}
 approved,err:=hongguoPublicWebMediaFromPage(publicWebPlayerFixture,req.seriesID,req.videoID)
 if err!=nil {t.Fatal(err)}
 got,err:=hongguoPublicModuleMedia(context.Background(),req,approved,hongguoPublicModuleV2)
 if err!=nil||got.URL!=approved.URL||got.Quality!=approved.Quality||got.Duration!=approved.Duration {t.Fatalf("v2 changed approved media: %v",err)}
}
