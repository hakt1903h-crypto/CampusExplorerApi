package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const baseAPIV1 = "https://eldenring.fanapis.com/api"

var (
	errAPIDown    = errors.New("api indisponible")
	errAPITimeout = errors.New("delai api depasse")
	errNotFound   = errors.New("ressource introuvable")
)

type StatValue struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

type Weapon struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Image       string      `json:"image"`
	Description string      `json:"description"`
	Category    string      `json:"category"`
	Weight      float64     `json:"weight"`
	Attack      []StatValue `json:"attack"`
	Defence     []StatValue `json:"defence"`
}

type Boss struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Image        string   `json:"image"`
	Description  string   `json:"description"`
	Location     string   `json:"location"`
	Drops        []string `json:"drops"`
	HealthPoints string   `json:"healthPoints"`
}

type Armor struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Image       string      `json:"image"`
	Description string      `json:"description"`
	Category    string      `json:"category"`
	Weight      float64     `json:"weight"`
	DamageNeg   []StatValue `json:"dmgNegation"`
	Resistance  []StatValue `json:"resistance"`
}

type NPC struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	Quote       string `json:"quote"`
	Location    string `json:"location"`
	Role        string `json:"role"`
	Description string `json:"description"`
}

type apiListResponse[T any] struct {
	Success bool `json:"success"`
	Count   int  `json:"count"`
	Data    []T  `json:"data"`
}

type apiSingleResponse[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

type cacheEntry struct {
	items     []CatalogItem
	fetchedAt time.Time
}

type EldenRingClient struct {
	httpClient *http.Client
	cacheTTL   time.Duration
	mu         sync.RWMutex
	cache      map[string]cacheEntry
}

func NewEldenRingClient() *EldenRingClient {
	return &EldenRingClient{
		httpClient: &http.Client{
			Timeout: 6 * time.Second,
		},
		cacheTTL: 5 * time.Minute,
		cache:    make(map[string]cacheEntry),
	}
}

func (c *EldenRingClient) getCached(key string) ([]CatalogItem, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.cache[key]
	if !ok {
		return nil, false
	}
	if time.Since(entry.fetchedAt) > c.cacheTTL {
		return nil, false
	}
	out := make([]CatalogItem, len(entry.items))
	copy(out, entry.items)
	return out, true
}

func (c *EldenRingClient) setCached(key string, items []CatalogItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := make([]CatalogItem, len(items))
	copy(cp, items)
	c.cache[key] = cacheEntry{
		items:     cp,
		fetchedAt: time.Now(),
	}
}

func (c *EldenRingClient) fetchJSON(endpoint string, target any) error {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", errAPIDown, err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return fmt.Errorf("%w: %v", errAPITimeout, err)
		}
		var netErr interface{ Timeout() bool }
		if errors.As(err, &netErr) && netErr.Timeout() {
			return fmt.Errorf("%w: %v", errAPITimeout, err)
		}
		return fmt.Errorf("%w: %v", errAPIDown, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode == http.StatusGatewayTimeout || resp.StatusCode == http.StatusRequestTimeout {
		return fmt.Errorf("%w: statut %d", errAPITimeout, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: statut %d", errAPIDown, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("%w: lecture corps: %v", errAPIDown, err)
	}

	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("%w: decodage json: %v", errAPIDown, err)
	}
	return nil
}

func parseHP(raw string) float64 {
	var num strings.Builder
	started := false
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			num.WriteRune(r)
			started = true
		} else if r == '.' && started && !strings.Contains(num.String(), ".") {
			num.WriteRune(r)
		} else if r == ',' {
			continue
		} else if started {
			break
		}
	}
	if num.Len() == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(num.String(), 64)
	if err != nil {
		return 0
	}
	return v
}

func sumAttack(stats []StatValue) float64 {
	var total float64
	for _, s := range stats {
		total += s.Amount
	}
	return total
}

func weaponToCatalogItem(w Weapon) CatalogItem {
	cat := strings.TrimSpace(w.Category)
	if cat == "" {
		cat = "Arme"
	}
	return CatalogItem{
		ID:          w.ID,
		Resource:    "weapons",
		Name:        w.Name,
		Image:       w.Image,
		Description: w.Description,
		Category:    cat,
		Secondary:   fmt.Sprintf("Poids : %.1f", w.Weight),
		MetricLabel: "Attaque totale",
		MetricValue: sumAttack(w.Attack),
		Weight:      w.Weight,
	}
}

func bossToCatalogItem(b Boss) CatalogItem {
	loc := strings.TrimSpace(b.Location)
	if loc == "" {
		loc = "Entre-Terre"
	}
	hp := parseHP(b.HealthPoints)
	secondary := fmt.Sprintf("Localisation : %s | Drops : %d", loc, len(b.Drops))
	if strings.TrimSpace(b.HealthPoints) != "" && hp == 0 {
		secondary += " | PV bruts : " + strings.TrimSpace(b.HealthPoints)
	}
	return CatalogItem{
		ID:          b.ID,
		Resource:    "bosses",
		Name:        b.Name,
		Image:       b.Image,
		Description: b.Description,
		Category:    loc,
		Secondary:   secondary,
		MetricLabel: "PV",
		MetricValue: hp,
		Location:    loc,
	}
}

func armorToCatalogItem(a Armor) CatalogItem {
	cat := strings.TrimSpace(a.Category)
	if cat == "" {
		cat = "Tenue"
	}
	return CatalogItem{
		ID:          a.ID,
		Resource:    "armors",
		Name:        a.Name,
		Image:       a.Image,
		Description: a.Description,
		Category:    cat,
		Secondary:   fmt.Sprintf("Poids : %.1f", a.Weight),
		MetricLabel: "Poids",
		MetricValue: a.Weight,
		Weight:      a.Weight,
	}
}

func npcToCatalogItem(n NPC) CatalogItem {
	role := strings.TrimSpace(n.Role)
	if role == "" {
		role = "PNJ"
	}
	loc := strings.TrimSpace(n.Location)
	if loc == "" {
		loc = "Entre-Terre"
	}
	return CatalogItem{
		ID:          n.ID,
		Resource:    "npcs",
		Name:        n.Name,
		Image:       n.Image,
		Description: firstNonEmpty(n.Description, n.Quote),
		Category:    role,
		Secondary:   fmt.Sprintf("Lieu : %s", loc),
		MetricLabel: "Citations / Role",
		MetricValue: float64(len(strings.TrimSpace(n.Quote))),
		Location:    loc,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (c *EldenRingClient) GetResourceCollection(resource string) ([]CatalogItem, bool, error) {
	if cached, ok := c.getCached(resource); ok {
		return cached, false, nil
	}

	var items []CatalogItem
	var apiErr error

	switch resource {
	case "weapons":
		var resp apiListResponse[Weapon]
		apiErr = c.fetchJSON(baseAPIV1+"/weapons?limit=100&page=0", &resp)
		if apiErr == nil {
			for _, w := range resp.Data {
				if strings.TrimSpace(w.ID) != "" && strings.TrimSpace(w.Name) != "" {
					items = append(items, weaponToCatalogItem(w))
				}
			}
		}
	case "bosses":
		var resp apiListResponse[Boss]
		apiErr = c.fetchJSON(baseAPIV1+"/bosses?limit=100&page=0", &resp)
		if apiErr == nil {
			for _, b := range resp.Data {
				if strings.TrimSpace(b.ID) != "" && strings.TrimSpace(b.Name) != "" {
					items = append(items, bossToCatalogItem(b))
				}
			}
		}
	case "armors":
		var resp apiListResponse[Armor]
		apiErr = c.fetchJSON(baseAPIV1+"/armors?limit=100&page=0", &resp)
		if apiErr == nil {
			for _, a := range resp.Data {
				if strings.TrimSpace(a.ID) != "" && strings.TrimSpace(a.Name) != "" {
					items = append(items, armorToCatalogItem(a))
				}
			}
		}
	case "npcs":
		var resp apiListResponse[NPC]
		apiErr = c.fetchJSON(baseAPIV1+"/npcs?limit=100&page=0", &resp)
		if apiErr == nil {
			for _, n := range resp.Data {
				if strings.TrimSpace(n.ID) != "" && strings.TrimSpace(n.Name) != "" {
					items = append(items, npcToCatalogItem(n))
				}
			}
		}
	default:
		return nil, false, errNotFound
	}

	if apiErr != nil {
		if errors.Is(apiErr, errNotFound) {
			return nil, false, errNotFound
		}
		fallbackItems, fbErr := loadFallbackCollection(resource)
		if fbErr == nil && len(fallbackItems) > 0 {
			return fallbackItems, true, nil
		}
		return nil, false, apiErr
	}

	c.setCached(resource, items)
	return items, false, nil
}

func (c *EldenRingClient) GetResourceDetail(resource, id string) (CatalogItem, bool, error) {
	items, fromFallback, err := c.GetResourceCollection(resource)
	if err == nil {
		for _, it := range items {
			if it.ID == id {
				return it, fromFallback, nil
			}
		}
	}

	switch resource {
	case "weapons":
		var resp apiSingleResponse[Weapon]
		if err := c.fetchJSON(baseAPIV1+"/weapons/"+id, &resp); err != nil {
			return CatalogItem{}, false, err
		}
		if resp.Data.ID == "" {
			return CatalogItem{}, false, errNotFound
		}
		return weaponToCatalogItem(resp.Data), false, nil
	case "bosses":
		var resp apiSingleResponse[Boss]
		if err := c.fetchJSON(baseAPIV1+"/bosses/"+id, &resp); err != nil {
			return CatalogItem{}, false, err
		}
		if resp.Data.ID == "" {
			return CatalogItem{}, false, errNotFound
		}
		return bossToCatalogItem(resp.Data), false, nil
	case "armors":
		var resp apiSingleResponse[Armor]
		if err := c.fetchJSON(baseAPIV1+"/armors/"+id, &resp); err != nil {
			return CatalogItem{}, false, err
		}
		if resp.Data.ID == "" {
			return CatalogItem{}, false, errNotFound
		}
		return armorToCatalogItem(resp.Data), false, nil
	case "npcs":
		var resp apiSingleResponse[NPC]
		if err := c.fetchJSON(baseAPIV1+"/npcs/"+id, &resp); err != nil {
			return CatalogItem{}, false, err
		}
		if resp.Data.ID == "" {
			return CatalogItem{}, false, errNotFound
		}
		return npcToCatalogItem(resp.Data), false, nil
	default:
		return CatalogItem{}, false, errNotFound
	}
}

func loadFallbackCollection(resource string) ([]CatalogItem, error) {
	path := filepath.Join("data", "fallback_"+resource+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	switch resource {
	case "weapons":
		var resp apiListResponse[Weapon]
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, err
		}
		var out []CatalogItem
		for _, w := range resp.Data {
			out = append(out, weaponToCatalogItem(w))
		}
		return out, nil
	default:
		return nil, errors.New("pas de copie locale pour cette ressource")
	}
}
