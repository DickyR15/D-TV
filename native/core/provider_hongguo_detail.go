package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"
)

type hongguoDetailEntry struct {
	Drama     Drama
	Chapters  []Chapter
	ExpiresAt time.Time
}

type hongguoDetailCall struct {
	done  chan struct{}
	entry hongguoDetailEntry
	err   error
}

func (downloader *Downloader) hongguoAppDetail(ctx context.Context, seriesID string) (hongguoDetailEntry, error) {
	if err := ctx.Err(); err != nil {
		return hongguoDetailEntry{}, err
	}
	if hongguoExactID(seriesID) == "" {
		return hongguoDetailEntry{}, errors.New("紅果劇集 ID 無效")
	}
	client := downloader.hongguoClient()
	client.mu.Lock()
	if err := ctx.Err(); err != nil {
		client.mu.Unlock()
		return hongguoDetailEntry{}, err
	}
	if cached, found := client.details[seriesID]; found && time.Now().Before(cached.ExpiresAt) && hongguoChaptersValid(seriesID, cached.Chapters) {
		client.mu.Unlock()
		return cached, nil
	}
	if pending := client.pending[seriesID]; pending != nil {
		client.mu.Unlock()
		select {
		case <-ctx.Done():
			return hongguoDetailEntry{}, ctx.Err()
		case <-pending.done:
			if err := ctx.Err(); err != nil {
				return hongguoDetailEntry{}, err
			}
			if (errors.Is(pending.err, context.Canceled) || errors.Is(pending.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				return downloader.hongguoAppDetail(ctx, seriesID)
			}
			return pending.entry, pending.err
		}
	}
	pending := &hongguoDetailCall{done: make(chan struct{})}
	client.pending[seriesID] = pending
	client.mu.Unlock()
	// Stage order (Chen 2026-12-24 EMPTY_RESPONSE): V5-signed native
	// detail first, with the module's own biz_param body shape; the
	// legacy-signed stage runs once only if V5 answers an empty body.
	// Same-stage repetition and session churn are deliberately absent:
	// both already failed on device. SDK and official-web stages follow
	// in fetchHongguoChapters.
	result, err := downloader.hongguoAppDetailRequest(ctx, http.MethodPost, "/novel/player/video_detail/v1/", nil, map[string]any{
		"series_id": seriesID,
		"biz_param": map[string]any{"video_id_type": 1, "source": 5, "detail_page_version": 0},
	})
	if err != nil && hongguoEmptyBodyStage(err) && ctx.Err() == nil {
		legacyResult, legacyErr := downloader.hongguoAppRequest(ctx, http.MethodPost, "/novel/player/video_detail/v1/", nil, map[string]any{"series_id": seriesID})
		if legacyErr == nil {
			result, err = legacyResult, nil
		} else {
			err = fmt.Errorf("detail stages exhausted: %v; %w", err, legacyErr)
		}
	}
	var entry hongguoDetailEntry
	if err == nil {
		entry, err = parseHongguoAppDetail(result, seriesID)
		if script, ok := ctx.Value(manifestRankingScriptKey{}).(string); ok && err == nil {
			raw, jsErr := manifestMetadataParse(ctx, script, "detailExport", manifestMetadataDetailProjection(result), seriesID)
			if jsErr == nil {
				parsed, e := decodeManifestV1Detail(raw, seriesID, entry.Chapters)
				jsErr = e
				if e == nil && parsed.Drama.Title == entry.Drama.DisplayTitle() {
					if entry.Drama.Desc == "" {
						entry.Drama.Desc = parsed.Drama.Desc
					}
					if entry.Drama.Intro == "" {
						entry.Drama.Intro = parsed.Drama.Intro
					}
				} else if e == nil {
					jsErr = errors.New("detail title mismatch")
				}
			}
			if jsErr == nil {
				downloader.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_detail", Source: sourceHongguo, Message: "backend=manifest_v1 native_snapshot=validated"})
			} else {
				downloader.recordDiagnostic(diagnosticEvent{Level: "warn", Event: "hongguo.manifest_detail", Source: sourceHongguo, Message: "backend=native fallback=parser_failed"})
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
		}
	}
	client.mu.Lock()
	if ctxErr := ctx.Err(); ctxErr != nil {
		entry, err = hongguoDetailEntry{}, ctxErr
	}
	if err == nil {
		if len(client.details) >= 128 {
			client.details = map[string]hongguoDetailEntry{}
		}
		entry.ExpiresAt = time.Now().Add(5 * time.Minute)
		client.details[seriesID] = entry
	}
	pending.entry, pending.err = entry, err
	delete(client.pending, seriesID)
	close(pending.done)
	client.mu.Unlock()
	return entry, err
}

func parseHongguoAppDetail(result map[string]any, seriesID string) (hongguoDetailEntry, error) {
	detail := nestedMap(result, "data", "video_data")
	returnedID := mapString(detail, "series_id_str", "series_id")
	if returnedID != seriesID {
		return hongguoDetailEntry{}, errors.New("红果 App 未返回所请求的剧集")
	}
	entry := hongguoDetailEntry{Drama: hongguoDramaFromAny(detail, "短剧")}
	seen := map[string]bool{}
	episodes := map[int]bool{}
	for _, row := range anyList(detail["video_list"]) {
		video, _ := row.(map[string]any)
		videoID := hongguoWebChapterID(video)
		index, err := strconv.Atoi(mapString(video, "vid_index"))
		if err != nil || index < 1 || videoID == "" {
			return entry, errors.New("紅果 App 集數編號或影片 ID 無效")
		}
		if identifier := mapString(video, "series_id"); identifier != "" && identifier != seriesID {
			return entry, errors.New("红果 App 返回了其他剧集的分集")
		}
		if seen[videoID] || episodes[index] {
			return entry, errors.New("红果 App 返回了重复分集")
		}
		seen[videoID], episodes[index] = true, true
		chapter := Chapter{
			ID: providerChapterID(sourceHongguo, seriesID, videoID), Source: sourceHongguo,
			Title: fmt.Sprintf("第%d集", index), VideoURL: "hongguo-cenc://" + videoID, CurrentEpisode: rawEpisode(index),
		}
		if vertical, ok := video["vertical"].(bool); ok {
			chapter.Vertical = &vertical
		}
		entry.Chapters = append(entry.Chapters, chapter)
	}
	sort.Slice(entry.Chapters, func(left, right int) bool {
		leftIndex, _ := strconv.Atoi(entry.Chapters[left].EpisodeString(left + 1))
		rightIndex, _ := strconv.Atoi(entry.Chapters[right].EpisodeString(right + 1))
		return leftIndex < rightIndex
	})
	total, _ := strconv.Atoi(mapString(detail, "episode_cnt"))
	if len(entry.Chapters) == 0 || total > len(entry.Chapters) {
		return entry, errors.New("红果 App 未返回完整分集，已尝试其他详情入口")
	}
	for index, chapter := range entry.Chapters {
		if chapter.EpisodeString(index+1) != strconv.Itoa(index+1) {
			return entry, errors.New("红果 App 分集列表不连续")
		}
	}
	return entry, nil
}

func (downloader *Downloader) hongguoCachedDrama(drama Drama) Drama {
	source, seriesID, valid := splitProviderDramaID(drama.ID)
	if !valid || source != sourceHongguo {
		return drama
	}
	client := downloader.hongguoClient()
	client.mu.Lock()
	defer client.mu.Unlock()
	if cached, found := client.details[seriesID]; found && time.Now().Before(cached.ExpiresAt) {
		return mergeDramaMetadata(cached.Drama, drama)
	}
	return drama
}
