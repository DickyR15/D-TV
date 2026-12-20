package core

// 排序與篩選 panel groups for the 2026-12-20 general batch
// (Chen: main categories are chips; subcategory/genre/area/year
// belong in 排序與篩選， never in the chip row). Option values are
// the sites' own filter parameters, verified live 2026-12-20:
// SA影視 tag_id/area/language/year/update_status/order from its
// SSR filter payload, 好片嚴選 subcategory type ids plus
// area/year/by path segments, 劇場TV class/area/year/by query
// values. ppnix filters live in its WebView catalog (the site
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

// saTagFilters: per-category subcategory tags (tag_id values from
// the site's filter payload; labels traditionalized for display,
// values unchanged).
var saTagFilters = map[string][][2]string{
	"movie": {
		{"33", "近期熱門"}, {"219", "劇情片"}, {"227", "喜劇片"},
		{"222", "動作片"}, {"234", "驚悚片"}, {"235", "愛情片"},
		{"226", "科幻片"}, {"239", "犯罪片"}, {"231", "懸疑片"},
		{"225", "奇幻片"}, {"236", "恐怖片"}, {"259", "戰爭片"},
		{"245", "動畫電影"}, {"243", "網路電影"}, {"242", "冒險片"},
		{"255", "同性片"}, {"280", "災難片"}, {"240", "歌舞片"},
		{"303", "經典片"},
	},
	"tv": {
		{"220", "國產劇"}, {"217", "歐美劇"}, {"228", "韓劇"},
		{"218", "日劇"}, {"232", "港劇"}, {"244", "台劇"},
		{"229", "泰劇"}, {"238", "男男劇"}, {"233", "其他劇"},
		{"237", "百合劇"}, {"241", "新馬劇"},
	},
	"variety": {
		{"216", "國產綜藝"}, {"224", "韓國綜藝"}, {"251", "歐美綜藝"},
		{"261", "港台綜藝"}, {"267", "日本綜藝"}, {"254", "耽美綜藝"},
		{"281", "新馬泰綜藝"}, {"274", "其他綜藝"},
	},
	"anime": {
		{"221", "日本動漫"}, {"223", "國產動漫"}, {"257", "耽美動漫"},
		{"248", "歐美動漫"}, {"296", "港台動漫"}, {"305", "韓國動漫"},
		{"290", "其他動漫"},
	},
	"documentary": {
		{"230", "紀錄片"},
	},
	"short": {
		{"263", "逆襲"}, {"308", "都市"}, {"265", "重生"},
		{"269", "穿越"}, {"264", "甜寵"}, {"268", "虐戀"},
		{"262", "強者"}, {"311", "職場"}, {"41", "系統"},
		{"810", "萌寶"}, {"312", "民國"}, {"313", "現代"},
		{"40", "AI"}, {"310", "年代"}, {"314", "架空"},
		{"309", "鄉村"}, {"316", "宮廷"}, {"317", "古代"},
		{"809", "神豪"}, {"36", "校園"}, {"37", "復仇"},
		{"277", "韓國"}, {"256", "中文BL短劇"},
	},
}

// haopianSubTypes: subcategory vodshow type ids per main category
// (site filter chips, verified live).
var haopianSubTypes = map[string][][2]string{
	"movie": {
		{"7", "動作片"}, {"8", "喜劇片"}, {"9", "愛情片"},
		{"10", "科幻片"}, {"11", "恐怖驚悚"}, {"12", "劇情片"},
		{"13", "戰爭犯罪"}, {"14", "奇幻冒險"},
	},
	"tv": {
		{"15", "陸劇"}, {"16", "港臺劇"}, {"17", "日韓劇"},
		{"18", "歐美劇"}, {"19", "海外劇"},
	},
	"variety": {
		{"20", "大陸綜藝"}, {"21", "港臺綜藝"}, {"22", "日韓綜藝"},
		{"23", "歐美綜藝"},
	},
	"anime": {
		{"24", "大陸動漫"}, {"25", "日本動漫"}, {"26", "歐美動漫"},
	},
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

var (
	haopianAreas = []string{
		"大陸", "香港", "臺灣", "美國", "韓國", "日本", "英國", "法國", "泰國",
	}
	juchangAreas = []string{
		"大陆", "香港", "台湾", "美国", "韩国", "日本", "英国", "泰国",
	}
	saAreas = []string{
		"内地剧", "美剧", "日剧", "韩剧", "港剧", "泰剧", "台剧", "印度剧",
	}
	saLanguages = []string{
		"国语", "英语", "日语", "韩语", "粤语", "泰语", "法语",
		"西班牙", "德语", "意大利", "其他",
	}
)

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
	if category == "" {
		category = "movie"
	}
	switch source {
	case sourceSA:
		groups := []catalogFilterGroup{}
		if tags := saTagFilters[category]; len(tags) > 0 {
			groups = append(groups, generalNewFilterGroup("tag_id", "類型", tags...))
		}
		groups = append(groups,
			generalNewFilterGroup("area", "地區", generalNewValuePairs(saAreas)...),
			generalNewFilterGroup("language", "語言", generalNewValuePairs(saLanguages)...),
			generalNewFilterGroup("year", "年份",
				[2]string{"current", "今年"}, [2]string{"last", "去年"},
				[2]string{"before", "更早"}, [2]string{"90", "90年代"},
				[2]string{"80", "80年代"}, [2]string{"old", "懷舊"}),
			generalNewFilterGroup("update_status", "連載狀態",
				[2]string{"1", "全集"}, [2]string{"0", "連載中"}),
			generalNewFilterGroup("order", "排序",
				[2]string{"issue_date", "上映時間"}, [2]string{"hot", "人氣高低"},
				[2]string{"score", "評分高低"}),
		)
		return groups
	case sourceHaopian:
		if category == "rank" {
			return nil
		}
		groups := []catalogFilterGroup{}
		if subs := haopianSubTypes[category]; len(subs) > 0 {
			groups = append(groups, generalNewFilterGroup("type", "子分類", subs...))
		}
		groups = append(groups,
			generalNewFilterGroup("area", "地區", generalNewValuePairs(haopianAreas)...),
			generalNewYearGroup(),
			generalNewFilterGroup("by", "排序",
				[2]string{"time", "按最新上線"}, [2]string{"score", "按口碑評分"}),
		)
		return groups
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
