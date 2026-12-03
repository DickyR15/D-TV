package core

import (
	"context"
	"encoding/json"
	"errors"
)

// This is a D-TV-owned logical endpoint, not an upstream Hongguo API.
// Only the exact selected episode may be read. The native verifier owns
// network access, episode scope, and clear-media validation. Never send
// this logical address to the network or expose the original provider body.
func manifestPublicMediaReadAddress(series, video string) string {
	return "https://dtv.invalid/api/v1/public-media/" + series + "/" + video
}

func installManifestPublicMediaRead(r *manifestV1Runtime, series, video string, verify func() (providerMedia, error)) error {
	if hongguoExactID(series) == "" || hongguoExactID(video) == "" || verify == nil {
		return errors.New("invalid public media read scope")
	}
	address := manifestPublicMediaReadAddress(series, video)
	read := func(ctx context.Context, _ string) (map[string]any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		approved, err := verify()
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		selected, err := manifestV1SelectApprovedMedia(mustManifestURL(approved.URL), approved)
		if err != nil {
			return nil, errors.New("public clear media not verified")
		}
		if len(selected.URL) > 8192 || len(selected.Referer) > 2048 {
			return nil, errors.New("public media response exceeds limits")
		}
		body, err := json.Marshal(map[string]any{
			"seriesId": series, "videoId": video, "url": selected.URL,
			"referer": selected.Referer, "quality": selected.Quality,
			"durationMs": selected.Duration.Milliseconds(),
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"status": 200, "url": address, "body": string(body),
			"headers": map[string]string{"content-type": "application/json"},
		}, nil
	}
	for _, text := range []bool{false, true} {
		broker := &manifestV1ReadBroker{
			approved: map[string]bool{address: true}, read: read,
			limit: 1, text: text,
		}
		if err := broker.install(r); err != nil {
			return err
		}
	}
	return nil
}
