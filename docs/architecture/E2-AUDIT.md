# Audit E2 — services médias restants (0.0.92)

Audit initial d’E2, établi le 29 novembre 2026 à partir du code du serveur. Il classe ce qui reste dans le noyau : **primitive commune** (à garder), **règle média** (à déplacer vers une famille ou un composant), ou **déjà extrait** (ne pas refaire). Il ne remplace pas la [roadmap](../ROADMAP.md), qui garde les critères de fin.

## Constat

| Service | Emplacement | Ce qui reste dans le noyau | Classement |
|---|---|---|---|
| Association d’album musical | `server/album_association.go` (`POST /api/v1/music/associate`) | Jusqu’à la 0.0.92, la règle « même album et même artiste d’album » du noyau décidait quels fichiers suivent une édition. Depuis la 0.0.93, le groupe vient du composant `catalogue-music` choisi ; le noyau garde transaction, droits et révisions. | Traité (lot 1, 0.0.93) |
| Profils (filmographie, discographie) | `server/experience.go` (`GET /api/v1/people/…`) | Appel du fournisseur via `ProfileProvider` (contrat existant) ; répartition des résultats par une liste figée `films`, `series`, `music`. | Contrat déjà extrait ; liste figée remplacée par les types déclarés par les familles en 0.0.99 (lot 5) |
| Sélections (rangées) | `server/experience.go` (`POST /api/v1/shelves`) | Surface déclarée par le fournisseur (`DiscoverySurface`), contrôle de la sélection et du contributeur. | Déjà extrait ; noyau = validation et permissions |
| Playlists | `server/music.go`, pochettes dans `experience.go` | Stockage, propriétaire, révision, limite de 100 et pochette sont communs. Mais le noyau impose encore que chaque élément soit un fichier d’une bibliothèque musicale (`l.kind='music'`) et lie les routes au module Musique. | Mixte : stockage, permissions et révisions à garder dans le noyau ; la règle « fichiers musicaux uniquement » appartient à l’extension Musique. Traité en 0.0.98 (lot 4) |
| Progression et état « vu » | `server/experience.go` (`PATCH /api/v1/media/{id}/state`) | Révision du fichier, propriétaire. | Primitive commune |
| Découverte locale | `server/discovery.go` | Jusqu’à la 0.0.94 : `videoKind`/`contentKind` figés ; rattachement d’un fichier à une œuvre différent pour la musique (lien d’album) et la vidéo (identifiant fournisseur) ; règle des épisodes propre aux séries ; noms `tmdb`/`musicbrainz` pour décider d’actualiser une fiche ; « regardé » pour tous les types. Depuis la 0.0.95, voir lot 2. | Traité (lot 2, 0.0.95), limites ci-dessous |
| File de métadonnées | `server/metadata_queue.go` | Jusqu’à la 0.0.96 : types traités (films, séries) écrits dans les requêtes et les routes ; titre de recherche et épisodes multiples propres aux séries. Depuis la 0.0.97, voir lot 3. | Orchestration traitée (lot 3, 0.0.97) ; règles Séries déclarées par le module de reconnaissance (lot 6, 0.0.101) |
| Recherche du catalogue | `server/catalogue_search.go` | Recherche locale déjà portée par les composants de catalogue. | Déjà extrait (à confirmer lors du lot 2) |
| Correspondances d’albums, images | `provider_album_matches.go`, `visual_metadata.go` | Contrats `AlbumMatches`, `ImageReferenceProvider` ; vérifications `music` liées au type demandé. | Déjà extrait ; noyau = permissions et transport |
| Pages et icônes | `server/ui_pages.go` | Liste figée des pages `films`, `series`, `music`. | Relève d’E5 (contributions UI), pas d’E2 |

Hors E2 : l’installateur de paquets fournisseurs propre à TMDB (E3) et les emplacements de composants définis par l’hôte (`server/extension_slots.go`, E3/E4).

## Lot 1 — association d’album (livré en 0.0.93)

**Problème :** l’association décide elle-même quels fichiers forment un album, alors que le composant de catalogue musical choisi fait déjà ce regroupement pour l’affichage. Deux règles différentes peuvent coexister ; remplacer le composant de catalogue ne change pas l’association.

**Proposition :** l’association utilise le groupe calculé par le composant `catalogue-music` sélectionné. Sans composant actif, elle est refusée avec un message clair, sans règle de remplacement cachée. Le noyau garde la transaction, les permissions (`edit` sur chaque bibliothèque) et la révision des fichiers.

Une clé de groupe vide signifie « fichier individuel » : seul le fichier choisi est associé, jamais l’ensemble des fichiers sans groupe. Le groupe est calculé et écrit dans une même session du composant : un changement, une désactivation ou un autre choix pendant le calcul annule l’écriture. Droits d’édition et révision de chaque fichier sont revérifiés dans la transaction.

**Complément 0.0.94 :** les droits sont relus dans la base au moment d’écrire (pas dans l’instantané de session) ; une modification de métadonnées ne changeant pas la révision, les données transmises au composant (fichiers visibles, noms, métadonnées) sont comparées à leur état actuel. Toute différence annule l’association.

**Preuve attendue :** un composant de catalogue de remplacement qui regroupe autrement change le résultat de l’association ; la désactivation pendant l’opération l’annule sans écriture partielle ; un fichier sans droit d’édition n’est jamais lié.

**Décision :** accordée par le propriétaire le 29 novembre 2026 (association refusée si aucun catalogue musical n’est actif).

## Lot 2 — rattachement des œuvres dans la découverte (0.0.95–96)

- **Une seule règle de rattachement** (`fileOfWork`), identique pour tous les types. Une association explicite (enregistrée par une famille, comme l’association d’album) est un choix manuel et prime : le fichier n’appartient alors qu’à cette œuvre (0.0.96). Sans association, sa propre identification désigne son œuvre (même type, fournisseur et identifiant). Un même identifiant dans un autre type reste une autre œuvre. Comparer des identifiants normalisés est une primitive du noyau.
- **Épisodes (fait en 0.0.101, voir lot 6) :** transformer un épisode en série (titre remplacé ; résumé, distribution et genres effacés) est une règle métier de la famille Séries, pas une primitive. La généralisation tentée en 0.0.95 est annulée en 0.0.96 : la règle est réservée aux séries, isolée et nommée dans `server/family_rules.go`. Elle devra être fournie par l’extension Séries (contrat à définir) ; ce regroupement n’est pas une extraction.
- **Actualisation des fiches :** le fournisseur déclare son format de fiche (`ProviderInfo.DetailVersion`) ; l’hôte ne nomme plus TMDB ni MusicBrainz. Un fournisseur désactivé pendant l’actualisation n’écrit rien.
- **Types et formulation :** `contentKind` lit la liste unique des familles (`availableModules`) ; la raison d’une suggestion utilise le mot de la famille (« regardé », « écouté »).

**Limites :** la liste des familles reste définie par l’hôte (E4/E5). `videoKind` (dans `family_rules.go`) reste utilisé par les demandes, les affiches et la file de métadonnées (lots suivants). Rattachement, actualisation et formulation sont rendus neutres dans le noyau sans être déplacés dans un composant installable . La règle des épisodes est déclarée par le module de reconnaissance depuis la 0.0.101 (lot 6).

## Lot 3 — file de métadonnées (0.0.97)

- **Orchestration commune :** file, pause, reprises, échecs, priorités et suivi restent dans le noyau. Les types traités viennent de la déclaration des familles (`module.Queued`) : Films et séries déclarent `films` et `series`, Musique n’en déclare aucun (identifiée par ses tags et ses associations). Requêtes, routes, relance des erreurs et messages ne nomment plus de type.
- **Preuve :** une déclaration de remplacement (musique traitée, films non) change ce que la file identifie ; sans type déclaré, rien n’est traité et les routes disparaissent ; un fournisseur désactivé pendant une recherche laisse le fichier en attente, sans échec ni écriture.
- **Famille Séries (fait en 0.0.101, voir lot 6) :** chercher un épisode par le titre de sa série et laisser un fichier multi-épisodes en vérification (`seriesQueueTitle` dans `server/family_rules.go`, même règle multi-épisodes dans `applyProvider`). Ces règles sont isolées et nommées, pas extraites.

**Limites :** la déclaration `Queued` appartient à la liste des familles définie par l’hôte (E4/E5) ; une famille installée par paquet ne peut pas encore la fournir.

## Lot 4 — playlists (0.0.98)

- **Primitive commune :** stockage, propriétaire, révision, limite de 100, conservation des morceaux indisponibles et pochette restent dans le noyau.
- **Règle de la famille :** les types acceptés viennent de la déclaration des familles (`module.Playlists` ; Musique déclare `music`). L’enregistrement, les routes, la pochette et le contrôle d’accès (`canPlaylists`) ne nomment plus la musique.
- **Droits actuels :** à l’enregistrement, le compte, la session et le droit de voir chaque fichier sont relus dans la transaction d’écriture (`currentRights`), suivant les règles de concurrence de `CONTRIBUTING.md`.
- **Preuve :** une déclaration de remplacement (films acceptés, musique refusée) change ce qui peut être enregistré ; sans déclaration, les routes disparaissent ; un accès retiré par l’API administrateur pendant un enregistrement le refuse sans écriture.

**Limites :** les adresses restent `/api/v1/music/playlists` pour ne pas casser l’interface ; leur renommage relève des contributions UI (E5). La déclaration appartient à la liste des familles définie par l’hôte (E4/E5).

## Lot 5 — profils (0.0.99)

- Les œuvres d’un profil (filmographie, discographie…) sont regroupées selon les types déclarés par les familles, dans l’ordre des familles (`familyKinds`, `familyOrder`), au lieu de la liste `films`, `series`, `music` écrite dans la route. Un type qu’aucune famille ne déclare est ignoré ; les modules actifs et les droits du compte restent vérifiés (`rememberPage`). Comportement inchangé avec les familles actuelles.
- **Preuve :** un autre ordre des familles change l’ordre des œuvres ; une famille qui ne déclare plus les films fait disparaître les films du profil ; un type inconnu fourni par le fournisseur n’apparaît pas.

## Lot 6 — règles vidéo et séries (0.0.100 pour `videoKind` ; proposition pour le reste)

**Livré en 0.0.100 :** `videoKind` est supprimé du serveur.
- Demandes de téléchargement : le serveur vérifie seulement qu’un connecteur sert ce type (`acquisitionconfig.ConnectorFor`) et borne la saison. La règle « un film n’a pas de saison » appartenait déjà au composant de demandes (`PreviewQuery.Validate`, appliquée par son opération `plan`) ; le doublon du serveur est retiré. Une demande de film avec saison reste refusée, par le composant.
- Choix d’affiche : les types concernés sont déclarés par les familles (`module.Posters` ; Films et séries déclare films et séries).

**Livré en 0.0.101 : les trois règles de la famille Séries** sont déclarées par le module de reconnaissance (décision du propriétaire : changer le contrat dans E2). Ces règles étaient :
1. une fiche d’épisode désigne la série entière (titre de la série, texte propre à l’épisode non repris) ;
2. la file cherche un épisode par le titre de sa série ;
3. un fichier contenant plusieurs épisodes garde sa fiche locale.

- **Contrat versionné** [`media.recognition.v2`](../../extension-kit/capabilities/recognition/v2/README.md). Pour chaque fichier accepté, `work.title`, `work.part` et `identification` (`automatic`, `manual`, `local`) sont obligatoires. `manual` bloque seulement l’identification automatique ; `local` interdit aussi le choix manuel.
- **Serveur :** trois primitives neutres dans `server/recognition_decisions.go`.
  - `identifiable` : le choix manuel est-il permis ?
  - `automaticTitle` : quel titre la file peut-elle chercher ?
  - `workRecord` : une partie ne prête pas son texte à la fiche de son œuvre.
  
  `server/family_rules.go` est supprimé. Aucun de ces fichiers ne nomme de type (test).
- **Pas d’interprétation des absences :** un module v1 ne déclare rien. Ses fichiers ne sont ni cherchés ni identifiables et ne créent pas de nouvelle œuvre ; les œuvres existantes restent affichées. Ils sont comptés « à réanalyser » avec une explication.
- **Bibliothèques existantes :**
  - la décision est enregistrée avec la fiche et conservée par l’enrichissement ;
  - chaque analyse la remplace par celle du module choisi, ou la retire pour un module v1, sans toucher identification, choix manuels ni progression ;
  - au démarrage, les fiches sans décision sont relues par leur nom ; un module désactivé pendant la relecture n’écrit rien ;
  - une écriture fondée sur une décision qui a changé est refusée.
- **Paquets :** reconnaisseurs fournis en 0.2.0. La migration 53 met à jour seulement une copie fournie intacte en 0.1.0. Elle ne recrée pas un module retiré, ne remplace pas un module importé et ne modifie aucune ancienne archive.
- **Association d’album (0.0.102) :** c’est aussi une identification manuelle, sans exception. Chaque fichier du groupe doit l’autoriser et sa décision est revérifiée dans la transaction d’écriture ; un seul refus annule tout (`album_recognition_test.go`).
- **Preuves** (`recognition_decisions_test.go`) : règles Séries de bout en bout ; ancien module v1 ; remplacement par v2 puis retour au v1 ; décision périmée refusée ; migration ; désactivation pendant la relecture.

## Règles et listes encore figées après les lots 1–5

Relevé du 30 novembre 2026 (recherche des noms de types dans `server/`, hors tests). Elles ne sont pas toutes du ressort d’E2 :

| Où | Quoi | Relève de |
|---|---|---|
| ~~`server/family_rules.go`~~ | Règles Séries : épisode → série, titre de recherche, multi-épisodes | Fait en 0.0.101 : déclarées par le module (`media.recognition.v2`), fichier supprimé |
| `album_association.go`, `experience.go` (association), `provider_album_matches.go`, `visual_metadata.go` et `permissions.go` (résolution d’artistes) | Services propres à la Musique. Leurs **règles métier** sont déjà hors du noyau : le regroupement d’album vient du composant de catalogue (lot 1), les correspondances d’albums et la résolution d’artistes viennent des contrats fournisseurs (`AlbumMatches`, `ResolveArtists`). Ce qui reste est le **raccordement** : routes `/music/…` et contrôles « type musique » qui lient ces services à la famille Musique. | Pas d’E2 : raccordement des routes à la famille (E4/E5) |
| `catalogue_packages.go`, `recognition_packages.go`, `extension_slots.go`, `extraction_packages.go`, `music_results.go` | Emplacements de composants par type | E3/E4 (emplacements définis par l’hôte) |
| `accounts.go` (premier administrateur), `media_bootstrap.go`, `family_repository_export.go` | Liste des types au démarrage et à l’export | E4 (familles installées) |
| `ui_pages.go`, `ui_screens.go`, `theme.go` | Pages, vues et sections | E5 (contributions UI) |
| `main.go` (`availableModules`, `familyOrder`) | Liste des familles et de leurs déclarations | E4/E5 : à fournir par les familles installées |
