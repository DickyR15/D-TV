package core

// 排序與篩選 panel groups for the general batch (Chen: main
// categories are chips; subcategory/genre/area/year belong in
// 排序與篩選， never in the chip row). ppnix filters live in its
// WebView catalog (the site blocks native fetches), so it offers
// no native groups here; gimyai groups live in provider_gimyai.go
// and 123Kubo groups in provider_kubo.go.

import "strings"

func generalNewFilterGroup(id, name string, pairs ...[2]string) catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for _, pair := range pairs {
		options = append(options, catalogFilterOption{ID: pair[0], Name: pair[1]})
	}
	return catalogFilterGroup{ID: id, Name: name, Options: options}
}

func generalNewValuePairs(values []string) [][2]string {
	pairs := make([][2]string, 0, len(values))
	for _, value := range values {
		pairs = append(pairs, [2]string{value, value})
	}
	return pairs
}

// generalNewFilterGroups returns the 排序與篩選 groups for one
// category ("" = 全部）. gimyai and 123Kubo offer native groups;
// retired sources return none.
func generalNewFilterGroups(source, category string) []catalogFilterGroup {
	source = canonicalProviderSource(source)
	category = generalNewNormalizeCategory(source, category)
	if source == sourceGimyAI {
		return gimyFilterGroups(category)
	}
	if source == sourceKubo {
		return kuboFilterGroups(category)
	}
	if source == sourceMaple {
		return mapleFilterGroups(category)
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
