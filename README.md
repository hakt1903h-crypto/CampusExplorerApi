# CampusLink Explorer — Elden Ring

## 1. Univers, public visé et fonctions réalisées
- **Univers** : Elden Ring (armes, boss avec localisation et PV, tenues, PNJ).
- **Public visé** : étudiants et joueurs souhaitant explorer et filtrer les données du jeu.
- **Fonctions (Socle & Niveau +)** :
  - Pages Accueil, Catalogue, Fiche détail, Favoris, À propos et Erreur avec en-tête et pied de page communs.
  - Consommation de 4 routes de l'API (`weapons`, `bosses`, `armors`, `npcs`) décodées dans des structs Go.
  - Recherche insensible à la casse sur plusieurs propriétés, deux filtres combinables (dont un filtre numérique minimum), tri et pagination (10, 20, 30 éléments par page).
  - Graphique SVG généré côté serveur.
  - Favoris enregistrés dans `data/favorites.json`, cache mémoire, mode secours avec copie locale et gestion des erreurs 400 / 404 / 502 / 504.

## 2. Prérequis et lancement depuis un clone propre
- Go 1.22 ou plus récent.
- Commandes :
  ```bash
  cd explorer
  go mod tidy
  go run .
