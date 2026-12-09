package core

import (
	"context"
	"strings"
)

func (engine *nativeEngine) nativeBeginPlayback(ctx context.Context, sequence int64) (context.Context, func(), error) {
	engine.playbackMu.Lock()
	defer engine.playbackMu.Unlock()
	if sequence <= engine.playbackSequence {
		return nil, nil, context.Canceled
	}
	if engine.playbackCancel != nil {
		engine.playbackCancel()
	}
	engine.playbackSequence = sequence
	playback, cancel := context.WithCancel(ctx)
	engine.playbackCancel = cancel
	finish := func() {
		cancel()
		engine.playbackMu.Lock()
		if engine.playbackSequence == sequence {
			engine.playbackCancel = nil
		}
		engine.playbackMu.Unlock()
	}
	return playback, finish, nil
}

func (engine *nativeEngine) nativeCancelPlayback(sequence int64) {
	engine.playbackMu.Lock()
	defer engine.playbackMu.Unlock()
	if sequence <= engine.playbackSequence {
		return
	}
	engine.playbackSequence = sequence
	if engine.playbackCancel != nil {
		engine.playbackCancel()
		engine.playbackCancel = nil
	}
}

func (engine *nativeEngine) nativeReleasePlayback(session string) {
	session = strings.TrimSpace(session)
	if session == "" || engine == nil {
		return
	}
	engine.mu.Lock()
	delete(engine.playbacks, session)
	engine.mu.Unlock()
}

func clonePlaybackHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		key := strings.TrimSpace(k)
		if key != "" {
			out[key] = v
		}
	}
	return out
}

func nativePlaybackPlanFromChoice(choice nativePlaybackChoice) nativePlan {
	plan := nativePlan{
		Local:      choice.local,
		URL:        strings.TrimSpace(choice.url),
		Headers:    clonePlaybackHeaders(choice.headers),
		Key:        strings.TrimSpace(choice.decryptionKey),
		Quality:    choice.quality,
		Qualities:  append([]int(nil), choice.qualities...),
		Session:    strings.TrimSpace(choice.session),
		RouteIndex: choice.routeIndex,
		RouteCount: choice.routeCount,
	}
	return plan
}
