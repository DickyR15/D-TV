package core

import (
	"fmt"
	"strconv"
	"strings"
)

func huangdouVIPFlag(item map[string]any) *bool {
	var known *bool
	for _, key := range []string{"is_vip", "isVip"} {
		value := strings.ToLower(mapString(item, key))
		if value == "true" || value == "1" || value == "y" {
			result := true
			return &result
		}
		if value == "false" || value == "0" || value == "n" {
			result := false
			known = &result
		}
	}
	switch strings.ToLower(mapString(item, "pay_type")) {
	case "vip", "money", "coin", "points", "paid":
		// pay_type=money is coin/points-paid access (audit
		// 2026-12-24); paid content carries the VIP marker
		// like every other source.
		result := true
		return &result
	case "free":
		result := false
		known = &result
	}
	for _, episode := range huangdouVIPEpisodes(item) {
		if episode > 0 {
			result := true
			return &result
		}
	}
	for _, episode := range huangdouList(item["episodes"]) {
		if huangdouEpisodePaid(episode) {
			result := true
			return &result
		}
	}
	return known
}

// huangdouEpisodePaid reports an episode-level paid marker:
// type vip/coin/points/money, or a positive coin/points price.
func huangdouEpisodePaid(episode map[string]any) bool {
	switch strings.ToLower(mapString(episode, "type")) {
	case "vip", "coin", "points", "money", "paid":
		return true
	}
	for _, key := range []string{"coin", "coins", "points", "point", "price"} {
		if value, err := strconv.ParseFloat(mapString(episode, key), 64); err == nil && value > 0 {
			return true
		}
	}
	return false
}

func huangdouVIPEpisodes(item map[string]any) []int {
	var result []int
	if values, ok := item["vip_episodes"].([]any); ok {
		for _, value := range values {
			if index, err := strconv.Atoi(fmt.Sprint(value)); err == nil && index > 0 && index <= 10000 {
				result = append(result, index)
			}
		}
	}
	return result
}

func huangdouEpisodeVIP(detail, episode map[string]any, seq int) bool {
	if strings.EqualFold(mapString(episode, "type"), "free") {
		return false
	}
	if huangdouEpisodePaid(episode) {
		return true
	}
	for _, index := range huangdouVIPEpisodes(detail) {
		if index == seq {
			return true
		}
	}
	if flag := huangdouVIPFlag(episode); flag != nil {
		return *flag
	}
	switch strings.ToLower(mapString(detail, "pay_type")) {
	case "vip", "money", "coin", "points", "paid":
		free, err := strconv.Atoi(mapString(detail, "free_episodes"))
		if err == nil && free >= 0 {
			return seq > free
		}
		// Paid series with no free-episode count: every
		// episode is paid, never silently free.
		return true
	}
	return false
}
