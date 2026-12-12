package core

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
)

// The bundled Hongguo JS maps category rows to vod_category=<type>
// (短劇/真人劇/漫劇/AI劇) and drops the genre fields the App API returned
// (category_name/tags/category_list), so the 1.0.7 genre chips
// (劇情/動作/反轉/古裝/…) and card genre labels never appear. The host
// observes the module's own approved-domain API responses during an
// invoke and restores genre/tag/year onto the reply rows by series id.
// The original JS is unchanged and no extra network request is made.
type hongguoGenreMeta struct {
	genre string
	tags  []string
	year  string
}

type hongguoGenreCollector struct {
	mu   sync.Mutex
	byID map[string]hongguoGenreMeta
}

func newHongguoGenreCollector() *hongguoGenreCollector {
	return &hongguoGenreCollector{byID: map[string]hongguoGenreMeta{}}
}

// observe parses one fetch response body. Non-JSON or oversized bodies
// and objects without a numeric series id are ignored; nothing from the
// body is logged or forwarded besides genre/tag/year metadata.
func (c *hongguoGenreCollector) observe(body string) {
	if c == nil || len(body) == 0 || len(body) > 8<<20 {
		return
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(body)))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.byID) > 4096 {
		return
	}
	c.walk(root, 0)
}

func (c *hongguoGenreCollector) walk(value any, depth int) {
	if depth > 12 || len(c.byID) > 4096 {
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		c.record(typed)
		if vd, ok := typed["video_data"].(map[string]any); ok {
			c.record(vd)
		}
		for _, child := range typed {
			c.walk(child, depth+1)
		}
	case []any:
		for _, child := range typed {
			c.walk(child, depth+1)
		}
	}
}

func (c *hongguoGenreCollector) record(row map[string]any) {
	id := mapString(row, "series_id_str", "series_id")
	if !hongguoNumericID.MatchString(id) {
		return
	}
	tags := mapStringSlice(row, "tags")
	for _, value := range anyList(row["category_list"]) {
		item, _ := value.(map[string]any)
		if name := mapString(item, "name"); name != "" && !slices.Contains(tags, name) {
			tags = append(tags, name)
		}
	}
	var categories []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(mapString(row, "category_schema")), &categories) == nil {
		for _, item := range categories {
			if item.Name != "" && !slices.Contains(tags, item.Name) {
				tags = append(tags, item.Name)
			}
		}
	}
	genre := mapString(row, "category_name", "categoryName")
	if genre == "" && len(tags) > 0 {
		genre = tags[0]
	}
	if genre == "" && len(tags) == 0 {
		return
	}
	meta := hongguoGenreMeta{genre: genre, tags: tags}
	if date := hongguoOnlineDate(row, time.Now()); len(date) >= 4 {
		meta.year = date[:4]
	}
	if existing, ok := c.byID[id]; ok {
		if existing.genre != "" && meta.genre == "" {
			meta.genre = existing.genre
		}
		if len(existing.tags) > len(meta.tags) {
			meta.tags = existing.tags
		}
		if existing.year != "" && meta.year == "" {
			meta.year = existing.year
		}
	}
	c.byID[id] = meta
}

// enrich restores genre metadata onto reply list rows in place. Rows the
// collector never saw keep the module's own values.
func (c *hongguoGenreCollector) enrich(reply map[string]any) int {
	if c == nil || reply == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	enriched := 0
	for _, value := range anyList(reply["list"]) {
		row, _ := value.(map[string]any)
		if row == nil {
			continue
		}
		meta, ok := c.byID[mapString(row, "vod_id")]
		if !ok {
			continue
		}
		if meta.genre != "" {
			row["vod_category"] = meta.genre
		}
		if len(meta.tags) > 0 && strings.TrimSpace(mapString(row, "vod_tag")) == "" {
			row["vod_tag"] = strings.Join(meta.tags, ",")
		}
		if meta.year != "" && strings.TrimSpace(mapString(row, "vod_year")) == "" {
			row["vod_year"] = meta.year
		}
		enriched++
	}
	return enriched
}
