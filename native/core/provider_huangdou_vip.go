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
	// Catalog rows carry no episode list, so two catalog-only
	// shapes leaked past hideVip (live sample 2026-12-24,
	// 120 rows: 91 paid-flagged, 13 free, 16 unknown):
	// a corner badge naming paid access （會員/金币/积分） on a
	// row whose pay_type says free (its detail episodes were
	// paid beyond episode 1), and pay_type absent on a
	// multi-episode row (8/8 sampled, detail paid beyond
	// episode 1 in 6/6 checked, last episode preview-only).
	// Both are paid content for the VIP marker/hideVip; a
	// single-episode row with no pay_type stays unknown.
	corner := mapString(item, "corner")
	for _, marker := range []string{"会员", "會員", "金币", "金幣", "积分", "積分", "VIP", "付费", "付費"} {
		if strings.Contains(corner, marker) {
			result := true
			return &result
		}
	}
	if strings.TrimSpace(mapString(item, "pay_type")) == "" && known == nil {
		if count, err := strconv.Atoi(mapString(item, "episode_count")); err == nil && count > 1 {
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
