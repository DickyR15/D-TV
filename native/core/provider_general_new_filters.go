package core

// 排序與篩選 panel groups for the 2026-12-20 general batch
// (Chen: main categories are chips; subcategory/genre/area/year
// belong in 排序與篩選， never in the chip row). Option values are
// the sites' own filter parameters, verified live 2026-12-20:
// 劇場TV class/area/year/by query values. ppnix filters live
// in its WebView catalog (the site
// blocks native fetches), so it offers no native groups here.

import (
	"strconv"
	"strings"
	"time"
)

func generalNewFilterGroup(id, name string, pairs ...[2]string) catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for _, pair := range pairs {
		options = append(options, catalogFilterOption{ID: pair[0], Name: pair[1]})
	}
	return catalogFilterGroup{ID: id, Name: name, Options: options}
}

func generalNewYearGroup() catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for year := time.Now().Year(); year >= 2015; year-- {
		value := strconv.Itoa(year)
		options = append(options, catalogFilterOption{ID: value, Name: value})
	}
	return catalogFilterGroup{ID: "year", Name: "年份", Options: options}
}

// juchangClasses: per-category 類型 values (site filter links;
// values stay in the site's simplified spelling, labels display
// traditional via the UI localizer).
var juchangClasses = map[string][]string{
	"movie": {
		"喜剧", "爱情", "恐怖", "动作", "科幻", "剧情", "战争", "警匪",
		"犯罪", "动画", "奇幻", "武侠", "冒险", "枪战", "悬疑", "惊悚",
		"经典", "青春", "文艺", "微电影", "古装", "历史", "运动",
		"农村", "儿童", "网络电影",
	},
	"tv": {
		"古装", "言情", "家庭", "犯罪", "科幻", "武侠", "战争", "喜剧",
		"悬疑", "都市", "历史", "谍战", "军旅", "奇幻", "偶像", "律政",
	},
	"variety": {
		"真人秀", "脱口秀", "选秀", "晚会", "访谈", "美食", "旅游",
		"音乐", "文化",
	},
	"anime": {
		"热血", "搞笑", "恋爱", "机战", "校园", "魔法", "冒险",
		"竞技", "治愈", "推理", "科幻", "奇幻",
	},
	"documentary": {
		"历史", "自然", "社会", "军事", "科技", "人文", "探案", "美食",
	},
}

var juchangAreas = []string{
	"大陆", "香港", "台湾", "美国", "韩国", "日本", "英国", "泰国",
}

func generalNewValuePairs(values []string) [][2]string {
	pairs := make([][2]string, 0, len(values))
	for _, value := range values {
		pairs = append(pairs, [2]string{value, value})
	}
	return pairs
}

// generalNewFilterGroups returns the 排序與篩選 groups for one
// category ("" = 全部 uses the 電影 groups, whose values apply
// across the aggregate listing).
func generalNewFilterGroups(source, category string) []catalogFilterGroup {
	source = canonicalProviderSource(source)
	category = generalNewNormalizeCategory(source, category)
	if category == "" && source != sourceGimyAI {
		category = "movie"
	}
	switch source {
	case sourceGimyAI:
		return gimyFilterGroups(category)
	case sourceJuchangTV:
		groups := []catalogFilterGroup{}
		if classes := juchangClasses[category]; len(classes) > 0 {
			groups = append(groups,
				generalNewFilterGroup("class", "類型", generalNewValuePairs(classes)...))
		}
		groups = append(groups,
			generalNewFilterGroup("area", "地區", generalNewValuePairs(juchangAreas)...),
			generalNewYearGroup(),
			generalNewFilterGroup("by", "排序",
				[2]string{"time", "時間"}, [2]string{"hits", "人氣"}),
		)
		return groups
	}
	return nil
}

// validGeneralNewFilters accepts only selections the panel itself
// offers for some category of the source (values are site filter
// parameters; anything else never reaches a URL).
func validGeneralNewFilters(source string, filters map[string]string) bool {
	if len(filters) > 6 {
		return false
	}
	allowed := map[string]map[string]bool{}
	for _, category := range generalNewCategories(source) {
		for _, group := range generalNewFilterGroups(source, category.ID) {
			values := allowed[group.ID]
			if values == nil {
				values = map[string]bool{}
				allowed[group.ID] = values
			}
			for _, option := range group.Options {
				values[option.ID] = true
			}
		}
	}
	for key, value := range filters {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !allowed[key][value] {
			return false
		}
	}
	return true
}
