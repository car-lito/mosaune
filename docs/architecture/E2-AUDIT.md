# Audit E2 — services médias restants (0.0.92)

Audit initial d’E2, établi le 29 novembre 2026 à partir du code du serveur. Il classe ce qui reste dans le noyau : **primitive commune** (à garder), **règle média** (à déplacer vers une famille ou un composant), ou **déjà extrait** (ne pas refaire). Il ne remplace pas la [roadmap](../ROADMAP.md), qui garde les critères de fin.

## Constat

| Service | Emplacement | Ce qui reste dans le noyau | Classement |
|---|---|---|---|
| Association d’album musical | `server/experience.go` (`POST /api/v1/music/associate`) | La règle « même album et même artiste d’album, sans tenir compte de la casse » décide quels fichiers suivent une édition. Elle double le regroupement déjà confié au composant `catalogue-music`. | Règle média : priorité 1 |
| Profils (filmographie, discographie) | `server/experience.go` (`GET /api/v1/people/…`) | Appel du fournisseur via `ProfileProvider` (contrat existant) ; répartition des résultats par une liste figée `films`, `series`, `music`. | Contrat déjà extrait ; seule la liste figée est à remplacer par les familles actives |
| Sélections (rangées) | `server/experience.go` (`POST /api/v1/shelves`) | Surface déclarée par le fournisseur (`DiscoverySurface`), contrôle de la sélection et du contributeur. | Déjà extrait ; noyau = validation et permissions |
| Playlists | `server/music.go`, pochettes dans `experience.go` | Stockage, propriétaire, révision, limite de 100, pochette. Aucune règle propre à la musique au-delà du type de média autorisé. | Primitive commune (collections personnelles), à garder ; le nom de route `music/` est historique |
| Progression et état « vu » | `server/experience.go` (`PATCH /api/v1/media/{id}/state`) | Révision du fichier, propriétaire. | Primitive commune |
| Découverte locale | `server/discovery.go` | `videoKind`/`contentKind` figés ; rattachement d’un fichier à une œuvre (`attachAvailability`) différent pour la musique (lien d’album) et la vidéo (identifiant fournisseur) ; numéro d’épisode des séries. | Règle média : priorité 2 |
| File de métadonnées | `server/metadata_queue.go` | Orchestration (file, reprises, échecs) commune, mais traitement réservé aux films/séries et règle propre aux séries. | Orchestration commune + règle média : priorité 3 |
| Recherche du catalogue | `server/catalogue_search.go` | Recherche locale déjà portée par les composants de catalogue. | Déjà extrait (à confirmer lors du lot 2) |
| Correspondances d’albums, images | `provider_album_matches.go`, `visual_metadata.go` | Contrats `AlbumMatches`, `ImageReferenceProvider` ; vérifications `music` liées au type demandé. | Déjà extrait ; noyau = permissions et transport |
| Pages et icônes | `server/ui_pages.go` | Liste figée des pages `films`, `series`, `music`. | Relève d’E5 (contributions UI), pas d’E2 |

Hors E2 : l’installateur de paquets fournisseurs propre à TMDB (E3) et les emplacements de composants définis par l’hôte (`server/extension_slots.go`, E3/E4).

## Premier lot proposé — association d’album

**Problème :** l’association décide elle-même quels fichiers forment un album, alors que le composant de catalogue musical choisi fait déjà ce regroupement pour l’affichage. Deux règles différentes peuvent coexister ; remplacer le composant de catalogue ne change pas l’association.

**Proposition :** l’association utilise le groupe calculé par le composant `catalogue-music` sélectionné. Sans composant actif, elle est refusée avec un message clair, sans règle de remplacement cachée. Le noyau garde la transaction, les permissions (`edit` sur chaque bibliothèque) et la révision des fichiers.

**Preuve attendue :** un composant de catalogue de remplacement qui regroupe autrement change le résultat de l’association ; la désactivation pendant l’opération l’annule sans écriture partielle ; un fichier sans droit d’édition n’est jamais lié.

**Décision à prendre :** ce lot change un comportement visible (association refusée si aucun catalogue musical n’est actif). Il demande l’accord du propriétaire.
