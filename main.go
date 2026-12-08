package main

import (
	"errors"
	"html/template"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

type App struct {
	client *EldenRingClient
	favs   *FavoritesStore
	tmpls  map[string]*template.Template
}

type PageData struct {
	Title        string
	ActiveNav    string
	Message      string
	ErrorCode    int
	ErrorMessage string
	FromFallback bool
	Counts       map[string]int
	Catalog      *CatalogResult
	Item         *CatalogItem
	Favorites    []CatalogItem
}

func loadTemplates() map[string]*template.Template {
	pages := []string{
		"index.html",
		"catalogue.html",
		"detail.html",
		"favorites.html",
		"about.html",
		"error.html",
	}
	out := make(map[string]*template.Template, len(pages))
	for _, p := range pages {
		out[p] = template.Must(template.ParseFiles(
			filepath.Join("templates", "layout.html"),
			filepath.Join("templates", p),
		))
	}
	return out
}

func (a *App) renderPage(w http.ResponseWriter, status int, name string, data PageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	tmpl, ok := a.tmpls[name]
	if !ok {
		http.Error(w, "Template introuvable", http.StatusInternalServerError)
		return
	}
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		log.Printf("erreur rendu template %s: %v", name, err)
	}
}

func (a *App) renderError(w http.ResponseWriter, status int, msg string) {
	a.renderPage(w, status, "error.html", PageData{
		Title:        "Erreur",
		ActiveNav:    "",
		ErrorCode:    status,
		ErrorMessage: msg,
	})
}

func (a *App) handleHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		a.renderError(w, http.StatusNotFound, "La page demandee n'existe pas.")
		return
	}

	resources := []string{"weapons", "bosses", "armors", "npcs"}
	counts := make(map[string]int)
	fallback := false

	for _, res := range resources {
		items, fb, err := a.client.GetResourceCollection(res)
		if err != nil {
			if errors.Is(err, errAPITimeout) {
				a.renderError(w, http.StatusGatewayTimeout, "L'API Elden Ring a mis trop de temps a repondre.")
				return
			}
			a.renderError(w, http.StatusBadGateway, "Impossible de joindre l'API Elden Ring.")
			return
		}
		if fb {
			fallback = true
		}
		counts[res] = len(items)
	}

	a.renderPage(w, http.StatusOK, "index.html", PageData{
		Title:        "Accueil - Elden Ring Explorer",
		ActiveNav:    "home",
		Counts:       counts,
		FromFallback: fallback,
	})
}

func (a *App) handleCatalogue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res := q.Get("type")
	if res == "" {
		res = "weapons"
	}
	if !isValidResource(res) {
		a.renderError(w, http.StatusBadRequest, "Parametre 'type' invalide. Valeurs acceptees : weapons, bosses, armors, npcs.")
		return
	}

	pageSize := 10
	if rawLimit := q.Get("limit"); rawLimit != "" {
		v, err := strconv.Atoi(rawLimit)
		if err != nil || (v != 10 && v != 20 && v != 30) {
			a.renderError(w, http.StatusBadRequest, "Parametre 'limit' invalide (10, 20 ou 30).")
			return
		}
		pageSize = v
	}

	page := 1
	if rawPage := q.Get("page"); rawPage != "" {
		v, err := strconv.Atoi(rawPage)
		if err != nil || v < 1 {
			a.renderError(w, http.StatusBadRequest, "Parametre 'page' invalide (entier >= 1).")
			return
		}
		page = v
	}

	fq := FilterQuery{
		Resource: res,
		Search:   strings.TrimSpace(q.Get("q")),
		Category: strings.TrimSpace(q.Get("category")),
		MinValue: strings.TrimSpace(q.Get("min")),
		SortBy:   strings.TrimSpace(q.Get("sort")),
		PageSize: pageSize,
		Page:     page,
	}

	collection, fromFallback, err := a.client.GetResourceCollection(res)
	if err != nil {
		if errors.Is(err, errAPITimeout) {
			a.renderError(w, http.StatusGatewayTimeout, "Delai depasse lors de l'appel a l'API.")
			return
		}
		a.renderError(w, http.StatusBadGateway, "L'API externe est indisponible.")
		return
	}

	catRes, err := FilterSortAndPaginate(collection, fq)
	if err != nil {
		a.renderError(w, http.StatusBadRequest, err.Error())
		return
	}
	catRes.FromFallback = fromFallback

	a.renderPage(w, http.StatusOK, "catalogue.html", PageData{
		Title:        resourceTitle(res) + " - Catalogue",
		ActiveNav:    res,
		Catalog:      &catRes,
		FromFallback: fromFallback,
	})
}

func (a *App) handleDetail(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res := q.Get("type")
	id := strings.TrimSpace(q.Get("id"))

	if !isValidResource(res) || id == "" {
		a.renderError(w, http.StatusBadRequest, "Parametres 'type' ou 'id' manquants ou invalides.")
		return
	}

	item, fromFallback, err := a.client.GetResourceDetail(res, id)
	if err != nil {
		if errors.Is(err, errNotFound) {
			a.renderError(w, http.StatusNotFound, "Element introuvable dans Elden Ring.")
			return
		}
		if errors.Is(err, errAPITimeout) {
			a.renderError(w, http.StatusGatewayTimeout, "Delai depasse lors de la recuperation de la fiche.")
			return
		}
		a.renderError(w, http.StatusBadGateway, "Erreur lors de la communication avec l'API.")
		return
	}

	a.renderPage(w, http.StatusOK, "detail.html", PageData{
		Title:        item.Name + " - Detail",
		ActiveNav:    res,
		Item:         &item,
		FromFallback: fromFallback,
	})
}

func (a *App) handleFavorites(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		res := r.FormValue("type")
		id := strings.TrimSpace(r.FormValue("id"))
		if !isValidResource(res) || id == "" {
			a.renderError(w, http.StatusBadRequest, "Donnees de favori invalides.")
			return
		}
		item, _, err := a.client.GetResourceDetail(res, id)
		if err != nil {
			a.renderError(w, http.StatusNotFound, "Impossible de trouver cet element.")
			return
		}
		added, err := a.favs.Toggle(item)
		if err != nil {
			a.renderError(w, http.StatusInternalServerError, "Erreur d'enregistrement des favoris.")
			return
		}
		favList, _ := a.favs.List()
		msg := "Element retire des favoris."
		if added {
			msg = "Element ajoute aux favoris."
		}
		a.renderPage(w, http.StatusOK, "favorites.html", PageData{
			Title:     "Favoris - Elden Ring Explorer",
			ActiveNav: "favorites",
			Favorites: favList,
			Message:   msg,
		})
		return
	}

	favList, err := a.favs.List()
	if err != nil {
		a.renderError(w, http.StatusInternalServerError, "Impossible de lire les favoris.")
		return
	}

	a.renderPage(w, http.StatusOK, "favorites.html", PageData{
		Title:     "Favoris - Elden Ring Explorer",
		ActiveNav: "favorites",
		Favorites: favList,
	})
}

func (a *App) handleAbout(w http.ResponseWriter, r *http.Request) {
	a.renderPage(w, http.StatusOK, "about.html", PageData{
		Title:     "A propos - Elden Ring Explorer",
		ActiveNav: "about",
	})
}

func main() {
	app := &App{
		client: NewEldenRingClient(),
		favs:   NewFavoritesStore(filepath.Join("data", "favorites.json")),
		tmpls:  loadTemplates(),
	}

	mux := http.NewServeMux()
	fs := http.FileServer(http.Dir("static"))
	mux.Handle("/static/", http.StripPrefix("/static/", fs))

	mux.HandleFunc("/", app.handleHome)
	mux.HandleFunc("/catalogue", app.handleCatalogue)
	mux.HandleFunc("/detail", app.handleDetail)
	mux.HandleFunc("/favoris", app.handleFavorites)
	mux.HandleFunc("/a-propos", app.handleAbout)

	addr := ":8080"
	log.Printf("Serveur Elden Ring Explorer demarre sur http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("arret du serveur: %v", err)
	}
}
