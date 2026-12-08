package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type CatalogItem struct {
	ID          string
	Resource    string
	Name        string
	Image       string
	Description string
	Category    string
	Secondary   string
	MetricLabel string
	MetricValue float64
	Weight      float64
	Location    string
}

type FilterQuery struct {
	Resource string
	Search   string
	Category string
	MinValue string
	SortBy   string
	PageSize int
	Page     int
}

type CatalogResult struct {
	Query         FilterQuery
	Categories    []string
	Items         []CatalogItem
	TotalFiltered int
	TotalPages    int
	HasPrev       bool
	HasNext       bool
	PrevPage      int
	NextPage      int
	PrevURL       string
	NextURL       string
	ChartSVG      template.HTML
	FromFallback  bool
}

func isValidResource(r string) bool {
	switch r {
	case "weapons", "bosses", "armors", "npcs":
		return true
	default:
		return false
	}
}

func resourceTitle(r string) string {
	switch r {
	case "weapons":
		return "Armes"
	case "bosses":
		return "Boss (Localisation & PV)"
	case "armors":
		return "Tenues"
	case "npcs":
		return "NPC"
	default:
		return "Catalogue"
	}
}

func FilterSortAndPaginate(all []CatalogItem, q FilterQuery) (CatalogResult, error) {
	searchLower := strings.ToLower(strings.TrimSpace(q.Search))
	catFilter := strings.TrimSpace(q.Category)

	var minVal float64
	hasMin := false
	if strings.TrimSpace(q.MinValue) != "" {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(q.MinValue), 64)
		if err != nil || parsed < 0 {
			return CatalogResult{}, fmt.Errorf("filtre numerique invalide")
		}
		minVal = parsed
		hasMin = true
	}

	catSet := make(map[string]struct{})
	for _, it := range all {
		if strings.TrimSpace(it.Category) != "" {
			catSet[it.Category] = struct{}{}
		}
	}
	categories := make([]string, 0, len(catSet))
	for c := range catSet {
		categories = append(categories, c)
	}
	sort.Strings(categories)

	var filtered []CatalogItem
	for _, it := range all {
		if searchLower != "" {
			haystack1 := strings.ToLower(it.Name)
			haystack2 := strings.ToLower(it.Description + " " + it.Secondary + " " + it.Category)
			if !strings.Contains(haystack1, searchLower) && !strings.Contains(haystack2, searchLower) {
				continue
			}
		}

		if catFilter != "" && !strings.EqualFold(it.Category, catFilter) {
			continue
		}

		if hasMin && it.MetricValue < minVal {
			continue
		}

		filtered = append(filtered, it)
	}

	switch q.SortBy {
	case "name_desc":
		sort.Slice(filtered, func(i, j int) bool {
			return strings.ToLower(filtered[i].Name) > strings.ToLower(filtered[j].Name)
		})
	case "value_desc":
		sort.Slice(filtered, func(i, j int) bool {
			return filtered[i].MetricValue > filtered[j].MetricValue
		})
	case "value_asc":
		sort.Slice(filtered, func(i, j int) bool {
			return filtered[i].MetricValue < filtered[j].MetricValue
		})
	default:
		q.SortBy = "name_asc"
		sort.Slice(filtered, func(i, j int) bool {
			return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
		})
	}

	if q.PageSize != 10 && q.PageSize != 20 && q.PageSize != 30 {
		q.PageSize = 10
	}
	if q.Page < 1 {
		q.Page = 1
	}

	totalFiltered := len(filtered)
	totalPages := (totalFiltered + q.PageSize - 1) / q.PageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if q.Page > totalPages {
		q.Page = totalPages
	}

	start := (q.Page - 1) * q.PageSize
	end := start + q.PageSize
	if start > totalFiltered {
		start = totalFiltered
	}
	if end > totalFiltered {
		end = totalFiltered
	}

	pageItems := filtered[start:end]

	hasPrev := q.Page > 1
	hasNext := q.Page < totalPages
	prevPage := q.Page - 1
	nextPage := q.Page + 1

	prevURL := buildPageURL(q, prevPage)
	nextURL := buildPageURL(q, nextPage)

	svg := buildBarChartSVG(filtered)

	return CatalogResult{
		Query:         q,
		Categories:    categories,
		Items:         pageItems,
		TotalFiltered: totalFiltered,
		TotalPages:    totalPages,
		HasPrev:       hasPrev,
		HasNext:       hasNext,
		PrevPage:      prevPage,
		NextPage:      nextPage,
		PrevURL:       prevURL,
		NextURL:       nextURL,
		ChartSVG:      svg,
	}, nil
}

func buildPageURL(q FilterQuery, targetPage int) string {
	params := url.Values{}
	params.Set("type", q.Resource)
	if q.Search != "" {
		params.Set("q", q.Search)
	}
	if q.Category != "" {
		params.Set("category", q.Category)
	}
	if q.MinValue != "" {
		params.Set("min", q.MinValue)
	}
	if q.SortBy != "" {
		params.Set("sort", q.SortBy)
	}
	params.Set("limit", strconv.Itoa(q.PageSize))
	params.Set("page", strconv.Itoa(targetPage))
	return "/catalogue?" + params.Encode()
}

func buildBarChartSVG(items []CatalogItem) template.HTML {
	counts := make(map[string]int)
	for _, it := range items {
		k := it.Category
		if k == "" {
			k = "Autre"
		}
		counts[k]++
	}

	type kv struct {
		Key   string
		Count int
	}
	var pairs []kv
	for k, v := range counts {
		pairs = append(pairs, kv{Key: k, Count: v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Count == pairs[j].Count {
			return pairs[i].Key < pairs[j].Key
		}
		return pairs[i].Count > pairs[j].Count
	})

	if len(pairs) > 6 {
		pairs = pairs[:6]
	}
	if len(pairs) == 0 {
		return template.HTML(`<svg width="640" height="80" viewBox="0 0 640 80" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Repartition par categorie"><rect x="0" y="0" width="100%" height="100%" fill="#151719" stroke="#2c2821"/><text x="16" y="45" font-size="14" fill="#e5cc99">Aucune donnee pour le graphique</text></svg>`)
	}

	maxVal := 1
	for _, p := range pairs {
		if p.Count > maxVal {
			maxVal = p.Count
		}
	}

	width := 640
	rowHeight := 34
	height := len(pairs)*rowHeight + 36
	barMaxWidth := 360

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 %d %d" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Repartition par categorie">`, width, height, width, height))
	sb.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#151719" stroke="#2c2821"/>`)

	for i, p := range pairs {
		y := 20 + i*rowHeight
		label := p.Key
		if len(label) > 22 {
			label = label[:22] + "..."
		}
		barW := (p.Count * barMaxWidth) / maxVal
		if barW < 4 {
			barW = 4
		}
		sb.WriteString(fmt.Sprintf(`<text x="12" y="%d" font-size="13" fill="#e5cc99">%s</text>`, y+14, template.HTMLEscapeString(label)))
		sb.WriteString(fmt.Sprintf(`<rect x="190" y="%d" width="%d" height="20" fill="#c8a96e"/>`, y, barW))
		sb.WriteString(fmt.Sprintf(`<text x="%d" y="%d" font-size="13" fill="#ffffff">%d</text>`, 198+barW, y+14, p.Count))
	}

	sb.WriteString(`</svg>`)
	return template.HTML(sb.String())
}

type FavoritesStore struct {
	mu       sync.Mutex
	filePath string
}

func NewFavoritesStore(filePath string) *FavoritesStore {
	return &FavoritesStore{filePath: filePath}
}

func (s *FavoritesStore) List() ([]CatalogItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return []CatalogItem{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []CatalogItem{}, nil
	}
	var items []CatalogItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *FavoritesStore) Toggle(item CatalogItem) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var items []CatalogItem
	if raw, err := os.ReadFile(s.filePath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		_ = json.Unmarshal(raw, &items)
	}

	idx := -1
	for i, existing := range items {
		if existing.Resource == item.Resource && existing.ID == item.ID {
			idx = i
			break
		}
	}

	added := false
	if idx >= 0 {
		items = append(items[:idx], items[idx+1:]...)
	} else {
		items = append(items, item)
		added = true
	}

	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return false, err
	}
	encoded, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(s.filePath, encoded, 0o644); err != nil {
		return false, err
	}
	return added, nil
}
