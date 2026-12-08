Pour modifier les réglages ou routes d’un fournisseur, appliquer les [règles communes de contrat HTTP, secrets et formulaires](../development/CONTRIBUTING.md#contrats-http-secrets-et-formulaires). Elles couvrent notamment la normalisation déclarée des clés, l’écriture dans le champ validé, les révisions et l’actualisation sans perte de saisie. Les chapitres versionnés ci-dessous décrivent l’évolution des capacités ; les règles communes restent applicables aux futures extensions.

## Migration officielle de MusicBrainz — 0.0.122 (préparation)

Étape 3 du lot 2c (#3), préparée avec une clé officielle de test. La signature officielle reste une étape distincte, faite par le propriétaire.
- **Paquet.** `musicbrainz.Release` fabrique le paquet `metadata.v1` (première version proposée : 1.0.0, `minCore` 0.0.122) : manifeste réel, relecture signée et test de démarrage avant écriture. L’outil `cmd/package-provider` le produit avec `-provider musicbrainz` ; TMDB reste la valeur par défaut. Le contrôle commun est dans `providers/official`.
- **Emplacement.** Avant la migration, MusicBrainz n’a pas de paquet : l’adaptateur intégré le sert avec le composant `music-results` choisi dans Musique. Son panneau l’indique (`builtin` dans l’état du paquet). L’emplacement accepte seulement un paquet signé par une clé officielle, d’identité exacte (`musicbrainz`, `mosaune.musicbrainz-provider`).
- **Migration.** C’est une installation explicite par la route du fournisseur, jamais automatique. Ensuite, l’adaptateur générique sert l’emplacement et l’adaptateur intégré refuse toute nouvelle demande.
- **Choix conservés.**
  - Un composant `music-results` de remplacement n’est jamais contourné : le paquet est refusé tant qu’il est choisi. Le contrôle est fait à la lecture du paquet, puis de nouveau dans la transaction d’écriture.
  - Le module démarre actif seulement si le composant fourni est choisi et actif. Un composant en pause ou retiré donne un module en pause. Le choix du composant n’est pas modifié.
  - L’accès réseau fixe de l’adaptateur intégré n’est pas un accord : le paquet attend l’accord à `metadata.http.v1`, annoncé par l’aperçu (`consentNeeded`). L’aperçu annonce aussi que le module restera actif (`activeAfterInstall`), sans version précédente à restaurer.
  - Un fournisseur absent de la composition (`-providers`) reste absent.
- **Après la migration.** L’emplacement reste sur l’adaptateur générique. Un retrait arrête les consultations, même après redémarrage : l’adaptateur intégré ne reprend pas. Une réinstallation démarre en pause et sans accord. Un paquet illisible est signalé, jamais remplacé.
- **Continuité (0.0.123, #16, #17).**
  - Les opérations de l’adaptateur intégré suivent le cycle de vie commun. L’installation garde ce cycle verrouillé pendant son écriture, puis les annule toutes : aucun résultat de l’ancien adaptateur n’est enregistré après la bascule.
  - Les références de pochettes enregistrées (`works.artwork_ref` des fiches MusicBrainz) et leurs images en cache prennent, dans la même transaction, la forme produite par le paquet (`visual:release/<référence>`). L’adaptateur générique n’a aucune règle propre à MusicBrainz.
- **Composant music-results.** Après la migration, il reste installé avec ses choix. Sa carte indique qu’il n’est plus utilisé par MusicBrainz (`unused`, calculé d’après le fournisseur qui le consomme). Son retrait devra préserver ses autres consommateurs et les installations non migrées.
- **Non inclus.** Essai dans l’interface, retrait du code Go propre à MusicBrainz. Depuis la 0.0.124, le paquet 1.0.0 signé officiellement est proposé par le dépôt fourni ; il n’est jamais installé automatiquement.
## Contrats complétés pour le paquet MusicBrainz — 0.0.120

Décisions de #15 (Refs #3). Ces trois ajouts demandent `minCore` 0.0.120. Les paquets existants ne changent pas.
- **Sous-domaines de redirection (`transport`).** Une source peut déclarer `redirectDomains`, par exemple `["archive.org"]` pour Cover Art Archive. Ses redirections peuvent alors atteindre les **sous-domaines** de ce nom (`ia800100.us.archive.org`), jamais le nom lui-même par cette voie.
  - **Le nom doit déjà être une origine exacte de la source** (adresse de base ou `redirects`). La portée élargit donc une destination déjà nommée ; elle n’en introduit pas une nouvelle.
  - **Format du nom :** DNS normalisé (minuscules, sans point final, sans joker) d’au moins deux labels. Pas d’adresse IP, pas de port. Au plus 4 noms par source. Interdit sur une source authentifiée.
  - **À chaque saut :** https seulement, sur le port par défaut, sans identifiant, et sous-domaine strict, découpé aux points. `archive.org` n’autorise ni `evilarchive.org`, ni `archive.org.exemple.invalid`. La chaîne reste limitée à 5 sauts, et le premier appel vise toujours l’adresse de base.
  - **Accord réseau :** l’aperçu, la carte et l’accord affichent `*.archive.org`. Ajouter une portée, l’élargir (une origine exacte devenue un ensemble de sous-domaines) ou la déplacer vers une autre source retire l’accord.
  - **Suffixes publics refusés (0.0.121) :** un nom qui est lui-même un suffixe public est refusé, même déclaré comme origine exacte : section ICANN (co.uk, com.au) ou privée (github.io). La liste maintenue (Public Suffix List, compilée dans golang.org/x/net/publicsuffix, disponible hors ligne) s’applique avec ses jokers et exceptions (*.ck, !www.ck). Un domaine enregistrable reste accepté (archive.org, bbc.co.uk, projet.github.io), avec ses seuls sous-domaines.
- **Configuration sans champ.** Un schéma de réglages peut déclarer `fields: []` (version 1 et titre obligatoires ; un schéma vide ou sans titre reste refusé).
  - Aucune valeur n’est acceptée.
  - L’interface affiche « Aucun réglage à renseigner » au lieu d’un formulaire.
  - Une mise à jour sans champ garde, en sommeil, les valeurs d’une version qui en déclarait ; elles reviennent avec la restauration.
  - Une liaison de transport vers un réglage absent reste invalide.
- **Présentation des éditions musicales.** `metadata.music-catalog.v1` transporte en option `presentation` (`presentation/v1.Result` : libellé, mots-clés, format d’aperçu) pour chaque édition.
  - Le module choisit le libellé (« Album », « Single », « EP » ou tout autre) ; le noyau n’en tient aucune liste.
  - La présentation est vérifiée, puis recopiée dans la recherche, les listes, les profils et les fiches.
  - Une présentation hors contrat fait refuser le résultat. Un serveur antérieur à 0.0.120 refuse un résultat qui en porte une.
- **Exemple.** Le fournisseur musical fictif déclare une édition « Pièce sonore » (`minCore` 0.0.120).
- **MusicBrainz.** Le vrai manifeste n’a aucun réglage, déclare `archive.org` et ses sous-domaines pour les pochettes, et transmet la présentation de `music-results`.
  - Le test d’installation ne change que l’identité et la clé.
  - La comparaison couvre aussi les pochettes d’édition redirigées et la présentation complète.

## Module MusicBrainz sur l’adaptateur générique — 0.0.119 (préparation)

Étape 2 du lot 2c, voie A (#3). Rien ne change pour une installation existante : l’adaptateur MusicBrainz actuel reste en service, aucune migration n’est faite.
- **Module.** `extension-kit/providers/musicbrainz/source` réutilise le code existant du composant `music-results` (`modules/musicresults` : requêtes, lecture des réponses, parcours des pochettes et portraits). Il sert les contrats communs `metadata.music-catalog.v1` et `metadata.visual.v1`, et lit MusicBrainz seulement par `metadata.http.v1` sur ses sources déclarées.
- **Déclarations.** `musicbrainz.GenericManifest` décrit le paquet : six sources (MusicBrainz à 1,1 s d’intervalle, Wikidata, Commons, Cover Art Archive avec sa redirection vers `archive.org`, deux origines d’images Wikimedia), recherche avec éditions similaires, rangée « prochaines sorties » par artiste, opérations `match`, `link`, `profile`, `artists` et parcours d’images. L’identité officielle (`musicbrainz`, `mosaune.musicbrainz-provider`) est une proposition : la migration la fixera.
- **Comparaison.** `TestMusicBrainzPortMatchesHostAdapter` installe ce module sous une identité d’essai et le compare à l’adaptateur actuel sur une source fictive locale. Les résultats et les requêtes sont identiques pour : recherche, découverte, éditions similaires, édition avec pistes, correspondance par titre, lien ou identifiant, identification d’artistes, prochaines sorties, pochette de groupe. Le profil a le même artiste, la même discographie et le même crédit de photo.
- **Écarts voulus.** Référence d’image `visual:release/…` ; le portrait est enregistré avec son crédit (#12) ; une rangée a une seule page.
- **Correction de l’adaptateur générique.** Un élément de liste musicale ne porte plus la version de fiche du fournisseur : seule une édition complète (`release`) la porte, comme avec l’adaptateur actuel.
- **Questions ouvertes avant la migration** (tranchées dans #15, réalisées en 0.0.120) :
  - **Hôtes de stockage d’archive.org.** Cover Art Archive redirige vers `archive.org`, puis vers un hôte de stockage variable (`ia….us.archive.org`). L’adaptateur actuel accepte tout `*.archive.org` ; un paquet ne peut déclarer que des origines exactes. Ce dernier saut est donc refusé : la plupart des pochettes d’édition manquent. Le test le vérifie.
  - **Paquet sans réglage.** Le format exige au moins un réglage. MusicBrainz n’en a aucun ; le test ajoute un réglage d’essai.
  - **Type de sortie.** L’adaptateur actuel indique « Album », « Single », « EP »… sur les cartes. `metadata.music-catalog.v1` ne transporte pas ce type.

## Corrections de la revue des fournisseurs musicaux — 0.0.118

Revue de la 0.0.117 (#11, #12, #13).
- **Capacités annoncées selon le paquet (#11).** `GET /api/v1/metadata/providers` donne `albumMatchModes`, les chemins de correspondance que le paquet installé sert réellement :
  - `id` toujours, car `release` est obligatoire ;
  - `title` avec `match` ;
  - `link` avec `link`.
  `albumMatches` est vrai dès qu’un chemin existe. `resolveArtists` exige `artists` et les profils.
  - Les routes appliquent la même règle. Une recherche par album sans `title` est refusée en 400, avant toute requête. L’identification d’artistes non offerte répond 404.
  - Le formulaire « Corriger l’association » ne montre que les champs des chemins annoncés.
  - Un adaptateur approuvé qui ne précise rien garde les trois chemins (compatibilité).
- **Crédit lié à l’image servie (#12).** Pour un portrait `visual:…`, l’hôte résout l’image et son crédit ensemble, sous la garde d’écriture du fournisseur.
  - Il enregistre l’image dans le stockage d’images commun et note quelle référence l’a produite, avec quel crédit. Cette note est une entrée du cache commun, conservée comme les autres images et sous la même limite.
  - Le profil pointe vers cette image précise (`…&image=<empreinte>`). Ce chargement ne relance jamais le parcours : une source qui change, un cache déjà rempli ou une source en panne ne peuvent plus séparer l’image de son crédit.
  - Une image inconnue ou demandée pour une autre référence répond 404.
  - Une interruption pendant le parcours n’enregistre rien.
- **Sélection d’après la déclaration (#13).** Le sens du paramètre d’une rangée (artiste ou type) vient de la déclaration de la rangée dans le paquet réellement appelé, jamais de sa valeur. `music` reste un identifiant d’artiste valide. Une rangée choisie par type refuse un artiste.
- **Cause d’une interruption (#14).** Dès que le contexte d’un parcours d’images est interrompu, l’hôte renvoie la cause de l’interruption, quelle que soit l’étape qui échoue : démarrage du moteur, réglages, requête. Il s’agit du délai total (« trop longue ») ou de la cause de l’appelant : désactivation, accord retiré, paquet changé. Une erreur survenue sans interruption reste celle de l’étape.
- **Exemple.** Le paquet musical fictif déclare en plus la rangée `nouveautes`, choisie par type.
- **Preuves** (`provider_music_review_test.go`, reprises des reproductions de la revue) :
  - annonce HTTP et appels réels avec sept sous-ensembles d’opérations, après installation, mise à jour et restauration ;
  - portrait avec source changeante, cache déjà rempli, source en panne au second chargement, référence étrangère, interruption ;
  - artiste `music`, rangées par artiste et par type, rangée retirée par une mise à jour.

## Fournisseurs musicaux génériques — 0.0.117

Troisième brique du lot 2c (voie A : paquet fournisseur autonome). Un paquet `metadata.v1` qui sert le seul type `music` répond au contrat `metadata.music-catalog.v1` (`extension-kit/capabilities/musiccatalog/v1`). Le contrat ne nomme aucun fournisseur ni service, et ne fixe aucun format d’identifiant (grammaire `musiccatalog.ID`).

- **Opérations.** Deux sont toujours servies :
  - `search` (texte) ;
  - `release` (une édition avec ses pistes, contributeurs, date, édition).
  Les autres sont déclarées dans `provider.music` :
  - `match` : correspondance d’albums par titre et artiste ;
  - `link` : le module reconnaît ses propres liens d’édition, l’hôte n’en connaît aucun ;
  - `profile` : artiste, détail, éditions, portrait ;
  - `artists` : identification d’artistes par leur nom.
  La surface de découverte déclare `similar` (éditions proches d’une édition) et les rangées. Une rangée peut être choisie par artiste (`contributors`) ; l’hôte lui transmet la date du jour.
- **Déclaration.** Il faut le type `music` seul, la capacité `metadata.music-catalog.v1` (sans les capacités vidéo) et `minCore` 0.0.117. Sont refusés : un paquet vidéo qui déclare `music`, et un paquet musical qui déclare des fonctions vidéo (`catalogue`, `videos`, identifiants).
- **Contrôles de l’hôte.**
  - Chaque requête est vérifiée contre la déclaration du paquet en service au moment de l’appel.
  - Chaque résultat est vérifié contre la requête : identité de l’édition ou de l’artiste demandé, page, bornes, pistes seulement pour `release`.
  - Les références d’images doivent être déclarées : chemin sur la source d’images, ou `visual:…` avec le parcours déclaré.
  - Provenance, adresses d’images et enregistrement restent ceux de l’hôte.
  - Six requêtes au plus par opération.
- **Portrait crédité.** Si le portrait d’un profil est une référence `visual:…`, l’hôte exécute le parcours, sept secondes au plus, pour obtenir le crédit (auteur, licence, page). Un portrait lent ou absent laisse le profil utilisable, sans image.
- **Routes.** Ce sont les routes existantes : découverte, rangées, profils, correspondance d’albums et identification d’artistes. Elles s’ouvrent à ce fournisseur dès qu’il sert la musique.
- **Preuve** (`provider_generic_music_test.go`), avec le paquet de démonstration `extension-kit/examples/music-provider` signé d’une clé de test, installé par les routes normales, contre une source fictive locale :
  - pause, puis refus avant toute requête jusqu’à l’accord ;
  - recherche avec la langue déclarée, éditions similaires, édition avec pistes ;
  - pochette suivie vers son miroir déclaré ; pochette absente ;
  - correspondance par titre et artiste, par identifiant et par lien reconnu ; liens étrangers refusés ;
  - prochaines sorties d’un artiste ; profil avec portrait crédité ; identification d’artistes ;
  - après une mise à jour qui retire des opérations, celles-ci sont refusées sans requête.
- **Ce qui ne change pas encore.** MusicBrainz reste servi par son adaptateur actuel et son composant `music-results`. La route historique `/api/v1/music/matches` (sans fournisseur) reste liée à MusicBrainz. Ces deux points relèvent du portage et de la migration (étapes suivantes).

## Images en plusieurs étapes — 0.0.116

Deuxième brique du lot 2c. Le parcours d’images en plusieurs étapes (`metadata.visual.v1`, `extension-kit/capabilities/visual/v1`) est une capacité commune. Il est ouvert à tout paquet qui passe les mêmes contrôles de signature, de déclaration et d’accord réseau, officiel ou non. Aucune clé communautaire n’est ajoutée.

- **Déclaration.** `provider.visuals: true`, la capacité `metadata.visual.v1` dans le module, un profil de transport et `minCore` 0.0.116. L’un sans l’autre est refusé.
- **Références.** Une image `visual:…` (grammaire `visual.Ref`) renvoyée par le module dans une fiche, un profil ou une liste est résolue par le parcours. Sans déclaration, elle est refusée.
- **Déroulement.** À chaque étape, l’hôte appelle l’opération `step` avec la référence, l’état opaque précédent (8 Kio au plus) et la dernière réponse JSON (statut 200 ou 404, 512 Kio au plus). Le module répond exactement une chose :
  - une requête JSON sur une source `json` déclarée (chemin et paramètres) ;
  - la requête finale d’image sur une source `image` déclarée : un chemin, ou une adresse absolue placée sous l’adresse de base de cette source, sans paramètre ;
  - « aucune image ».
  Après un 404, JSON ou image, le module choisit son repli.
- **Ce que le module ne reçoit jamais.** Ni les octets de l’image, ni la clé de la source, ni service réseau pendant une étape : l’hôte exécute la requête, avec la clé déclarée pour une source JSON, jamais pour une source d’images.
- **Crédits.** La requête finale peut porter un crédit lu par le module : auteur, licence, page `https`. L’hôte le rend avec l’image (`VisualImage`). Son affichage viendra avec les contrats musicaux.
- **Bornes fixées par l’hôte**, identiques pour tous :
  - six étapes ;
  - 1 Mio de réponses JSON cumulées ;
  - vingt secondes au total, en plus du délai de chaque requête ;
  - une seule image, bornée par sa source.
  Le moteur d’un paquet qui déclare le parcours accepte une entrée de 1 Mio, comme le composant Musique ; les autres gardent 64 Kio.
- **Arrêt.** Le parcours entier est un seul appel du fournisseur. La désactivation, le retrait de l’accord ou un changement de paquet l’interrompent : aucune image ni aucun crédit n’est rendu. Une réponse JSON d’une étape déjà terminée a pu entrer dans le cache commun, si sa source déclare une durée de cache ; l’interruption ne l’efface pas.
- **Preuve** (`provider_visual_test.go`), avec le paquet d’exemple installé par les routes normales et une source fictive locale :
  - refus sans accord ; portrait en deux étapes, avec son crédit ; replis après un 404 JSON et après un 404 d’image ;
  - refus d’une adresse d’une autre origine, d’une image demandée à une source JSON et d’une source inconnue ;
  - arrêt au-delà de six étapes, de 1 Mio de réponses JSON cumulées et de la durée totale ;
  - interruption par désactivation, retrait de l’accord et mise à jour vers une version sans parcours ; les références sont ensuite refusées.

## Redirections déclarées par source — 0.0.115

Première brique du lot 2c (MusicBrainz sur l’adaptateur générique), décidée par le propriétaire le 4 décembre 2026. Une source du profil de transport peut déclarer `redirects` : les autres origines vers lesquelles ses réponses peuvent rediriger.

```json
{"id": "images", "baseURL": "https://images.exemple.invalid", "format": "image", "maxBytes": 1048576, "timeoutMs": 5000, "redirects": ["https://miroir.exemple.invalid"]}
```

- **Forme.** Une origine `https://hôte` en minuscules, sans port, chemin, paramètre ni fragment. Au plus quatre par source, différentes de l’origine de la source.
- **Aucun secret transmis.** Une source avec clé (`auth`) ne peut rien déclarer : sa clé n’est jamais envoyée vers une autre origine.
- **Contrôle à chaque étape.** La première requête vise toujours l’adresse de base. Chaque redirection doit rejoindre l’adresse de base ou une origine déclarée par cette même source, en `https`. La chaîne est bornée à cinq redirections. Dans l’adaptateur générique, une source sans déclaration ne suit aucune redirection, même vers sa propre origine.
- **Accord réseau.** Les destinations déclarées apparaissent dans la carte du fournisseur et dans la description de l’accès demandé. Une mise à jour qui ajoute une destination, ou la déplace vers une autre source, retire l’accord jusqu’à un nouvel accord de l’administrateur ; l’aperçu l’annonce (`consentNeeded`). Retirer une destination ne retire pas l’accord. Le lot 3 affinera ce retrait source par source.
- **Versions.** Un paquet qui déclare des redirections exige `minCore` 0.0.115 ; un cœur plus ancien refuse le champ inconnu. Le profil `tmdb.v1` et le composant musical actuel gardent leurs origines fixes et refusent toute déclaration.
- **Preuve** (`provider_redirects_test.go`), avec le paquet d’exemple et une source fictive locale :
  - une redirection non déclarée est refusée ;
  - la mise à jour qui déclare un miroir retire l’accord ; la redirection est suivie après le nouvel accord ;
  - une origine non déclarée (directement ou après le miroir), un passage en `http` et une boucle sont refusés ;
  - une origine déclarée n’est jamais visée directement ;
  - la restauration sans miroir garde l’accord et ne suit plus la redirection.

## Migration officielle de TMDB — 0.0.111

L’emplacement `tmdb` accepte deux sortes de paquets :
- les versions `tmdb.v1` publiées (0.4.0–0.8.0), exécutées par l’adaptateur TMDB de l’hôte ;
- les versions `metadata.v1` à partir de 0.9.0, exécutées par l’adaptateur générique.

**Conditions d’acceptation d’une version `metadata.v1`** (toutes requises) :
- signature par une clé officielle, jamais une clé communautaire ;
- identité officielle exacte : fournisseur `tmdb`, module `mosaune.tmdb-search` (`ValidateOfficialGeneric`, profil `tmdb.PackageProfile`) ;
- module appartenant à l’emplacement TMDB (`provider_modules`) ;
- test de démarrage réussi.

Le préfixe `mosaune.*` reste refusé par le profil communautaire et par la route d’installation des nouveaux fournisseurs. Le nom « mosaune » et le champ éditeur ne prouvent rien.

**Déroulement.** La migration est une mise à jour ordinaire, décidée par l’administrateur. Mosaune ne l’applique jamais d’office et ne réinstalle pas un paquet retiré. Après l’installation, le catalogue remplace l’adaptateur de l’emplacement (`recomposeProvider`). L’ancien adaptateur est arrêté et ses appels en cours sont annulés. Au redémarrage, le paquet installé décide de l’adaptateur.

**Choix conservés.**
- **Préservés :** activation du module, état du fournisseur (désactivé reste désactivé), réglages et clé (même identité de module), version précédente restaurable.
- **Interrupteurs :** l’adaptateur générique n’a qu’un interrupteur, qui met à jour les deux états enregistrés.
- **Réinstallation après retrait :** elle démarre en pause et sans accord.

**Accord réseau.** L’ancien accord couvre `tmdb.api.v1`, dont l’hôte vérifiait chaque requête. `metadata.http.v1` laisse le module choisir ses chemins sur les sources déclarées : c’est un accès plus large. Il n’est donc jamais déduit de l’ancien accord.
- **Après la migration :** le module attend l’accord de l’administrateur, sans aucun accès réseau avant. L’aperçu l’annonce (`services`, `consentNeeded`).
- **Après une restauration de 0.8.0 :** l’ancien service attend lui aussi un nouvel accord.
- **Refus et retrait :** un refus reste un refus. Retirer l’accord pendant un appel l’arrête, sans enregistrer son résultat.

**Commandes concurrentes (0.0.112, #9).** L’état du fournisseur, l’interrupteur du module et les accords sont appliqués à l’adaptateur en service : la route désigne le fournisseur après avoir lu la demande, sous le verrou des changements de paquet et des recompositions. Un adaptateur remplacé refuse toute commande (409). La recomposition arrête l’ancien adaptateur avant que le nouveau ne lise l’état enregistré. Depuis 0.0.113 (#10), il en va de même pour l’installation, la restauration et le retrait de paquet. La recomposition vérifie aussi que l’adaptateur générique exécute exactement le paquet enregistré.

**Parcours administrateur (0.0.114).** Après la migration, la carte TMDB propose un seul interrupteur, le panneau du paquet et les réglages. L’état d’exécution (installé, mode de secours, accès en ligne) est donné pour tout adaptateur qui l’indique, et l’aperçu de mise à jour signale un nouvel accord nécessaire. Preuve : `TestTMDBAdminJourneyAfterMigration`.

**Fabrication.** `cmd/package-provider` passe par `tmdb.Release`, qui construit le manifeste générique puis vérifie l’archive produite avant de l’écrire (voir `extension-kit/PAQUETS-FOURNISSEURS.md`).

**Preuves.**
- `server/provider_tmdb_slot_test.go`, avec une clé officielle de test et les archives produites par `tmdb.Release` :
  - catalogue neuf puis existant ;
  - aperçu, migration, accord et révocation pendant un appel ;
  - redémarrage, restauration, choix de version conservé au redémarrage ;
  - fournisseur désactivé, module en pause, accord refusé, paquet retiré puis réinstallation ;
  - refus : clé communautaire, autre module officiel, route communautaire, identité `tmdb` prise par un paquet communautaire, échec du test de démarrage, module appartenant à un autre fournisseur, aperçu périmé.
- `extension-kit/cmd/package-provider` : l’outil réel dans un dossier temporaire.

**Reste :** une recette dans l’interface, puis le retrait du Go propre à TMDB. Le paquet 0.9.0 signé officiellement est proposé par le dépôt fourni depuis la 0.0.124, sans installation automatique.

## Module TMDB porté sur l’adaptateur générique — 0.0.110

Deux déclarations de présentation, qui exigent `minCore` 0.0.110 :

| Déclaration | Effet | Contrôles de l’hôte |
|---|---|---|
| `provider.detailVersion` | Version du format des fiches. Une fiche enregistrée avec une version plus ancienne est redemandée à l’affichage. La fiche reçoit cette version, écrite par l’hôte. | Entier de 0 à 1000 |
| `provider.attributionLogo` | Logo d’attribution exigé par les conditions de la source | Fichier à la racine servi par Mosaune (`/nom.svg` ou `/nom.png`), jamais une adresse extérieure |

Limite : le logo désigne un fichier déjà servi par Mosaune. Un paquet tiers signé par une clé reconnue pourrait donc afficher le logo d’un autre service à côté de sa propre attribution.

**Module TMDB 0.9.0 (non publié).** `extension-kit/providers/tmdb/source` ne demande plus que `metadata.http.v1/get` sur la source déclarée `api`. `tmdb.GenericManifest` décrit tout ce que l’hôte appliquait en Go :
- sources ;
- types servis ;
- découverte et rangées ;
- personnes et affiches ;
- route d’identifiant TVDB ;
- bandes-annonces YouTube (`watch` = `https://www.youtube.com/watch?v=`, `ref` = `yt`, miniatures `trailers` au chemin `/{key}/hqdefault.jpg`) ;
- version de fiche 2 et logo.

Sous son identité officielle (`tmdb`, `mosaune.tmdb-search`), ce manifeste est refusé par le profil communautaire : seule la migration officielle contrôlée pourra l’accepter. Les archives signées 0.4.0–0.8.0 restent inchangées et continuent de passer par l’adaptateur TMDB de l’hôte.

**Preuve de non-régression** (`server/provider_tmdb_generic_test.go`). Le module porté est installé par les routes normales sous une identité d’essai (`tmdb-essai`, `org.essai.tmdb`, clé de test) et exécuté par l’adaptateur générique. L’ancien adaptateur exécute le paquet signé 0.8.0. Sur la même source TMDB fictive, les deux donnent des résultats identiques et envoient les mêmes requêtes (chemins, paramètres, authentification) pour :
- la recherche de films et de séries ;
- les fiches de film et d’épisode, avec bandes-annonces et repli sur `/videos` ;
- la découverte et les œuvres similaires ;
- les trois rangées ;
- une personne, les affiches et l’identifiant TVDB ;
- une affiche et une miniature.

Informations du fournisseur, surface de découverte et types d’images : identiques.

## Fonctions déclarées de l’adaptateur générique — 0.0.108

Contrats ajoutés pour migrer TMDB (E3, lot 2b) sans code propre à un fournisseur. Tous exigent `minCore` 0.0.108 : un cœur plus ancien refuse le paquet au lieu de l’afficher sans ses fonctions.

| Déclaration | Effet | Contrôles de l’hôte |
|---|---|---|
| `discovery` (contrat `discovery/v1`) | Recherches de découverte, œuvres similaires (`similar`) et rangées, par `metadata.video-catalog.v1` (`discover`, `shelf`) | Types servis seulement ; rangées sélectionnées par type (`selector: kind`) ; langue et région du profil |
| `provider.catalogue` : `profile`, `posters` | Pages de personnes et choix d’affiches | Opération refusée si non déclarée ; sans `posters`, aucune option ; sans `profile`, `profiles: false` et route 404 |
| `identifiers` (contrat `IDENTIFIERS.md`) | Identifiants externes, par exemple pour les demandes | Route lue par l’hôte sur une source JSON déclarée, un seul champ extrait, types servis seulement |
| `provider.videos` | Bandes-annonces | Adresse = `watch` + clé (`[A-Za-z0-9_-]{1,64}`). `watch` doit finir par `/` (clé dans un segment du chemin, sans paramètres) ou par `=` dans ses paramètres (clé comme valeur) ; tout autre modèle est refusé (0.0.109). L’hôte vérifie aussi que l’adresse finale garde le schéma et le domaine déclarés. Miniature = `ref:clé`, obtenue par l’hôte sur la source d’images `thumbnails`, au chemin `thumbnailPath` (`{key}` une fois) |

Le module déclare `metadata.video-catalog.v1` exactement quand `discovery` ou `catalogue` est présent. Chaque appel du catalogue reçoit **1** requête réseau. La déclaration est relue sur le paquet effectivement appelé, pas sur un état antérieur. Les résultats sont validés par le contrat `videocatalog.v1`, puis recopiés champ par champ ; les adresses d’images sont produites par l’hôte. Une fiche qui contient un lien vidéo non déclaré, ou une miniature d’une autre clé, est refusée.

La forme 0.0.105 (recherche et fiche seules) reste valide. Preuve : `server/provider_generic_catalogue_test.go`, avec le paquet réel `extension-kit/examples/provider` contre une source fictive locale :
- découverte, œuvres similaires, rangée (route normale), personne (route normale), affiches, identifiants, bandes-annonces et miniatures ;
- puis mise à jour vers un paquet sans ces déclarations : plus rien n’est proposé, et les liens vidéo devenus non déclarés font refuser la fiche.

## Adaptateur générique `metadata.v1` — 0.0.105

Un fournisseur inconnu du serveur s’installe depuis son seul paquet signé. Le serveur ne contient aucun code propre à ce fournisseur : `server/provider_generic.go` exécute les déclarations du paquet.

**Déclaration** (`provider` dans `extension.json`, profil `adapter: "metadata.v1"`, `minCore` 0.0.105 ou plus, vérifiée par `packageformat.ValidateGeneric`) :
- `id` : identité du fournisseur (`^[a-z][a-z0-9-]{0,63}$`). Les identités des adaptateurs approuvés (`tmdb`, `musicbrainz`) sont réservées, même s’ils ne sont pas chargés ;
- `kinds` : `films` et/ou `series` ;
- `website`, `attribution` : affichés tels quels ;
- `images` : source du profil de transport, au format `image`, sur laquelle les références d’images sont résolues.

**Module :** exactement `system.health.v1`, `metadata.search.v1` et `metadata.video-details.v1`, sans dépendance. Son seul accès réseau est le service `metadata.http.v1`, opération `get`, avec `{source, path, query}` :
- `source` : une source **JSON** déclarée ; jamais la source d’images ;
- `path` : chemin sûr sous l’adresse de base ;
- `query` : 16 paramètres au plus, sans la clé d’authentification.

L’hôte ajoute lui-même la clé (champ secret déclaré par la source), applique tailles, délais, cadence et cache, et refuse toute redirection hors de la source. Budget : 2 requêtes par recherche, 6 par fiche. Un module sans service ne déclare ni transport ni images.

**Résultats :** validés par les contrats versionnés, puis recopiés champ par champ dans la fiche. La provenance, les adresses d’images et l’état du catalogue sont écrits par l’hôte. Les références d’images suivent une grammaire unique (`/chemin.jpg|jpeg|png|webp`). Les bandes-annonces (liens externes) n’en font partie que si le paquet les déclare (0.0.108) ; sinon, une fiche qui en contient est refusée.

**Parcours :**
- aperçu puis installation par `POST /api/v1/provider-package-installs/preview|install` (administrateur). L’aperçu montre l’accès en ligne demandé ;
- le fournisseur rejoint la composition **en pause**. L’accès réseau commence refusé jusqu’à l’accord de l’administrateur (`/api/v1/extensions/{module}/authorizations`) ;
- réglages sous l’identité du module ; la langue et la région déclarées par le profil de transport sont appliquées ;
- mises à jour, restauration et retrait passent par l’installateur générique (`/api/v1/provider-packages/{id}/…`). Un changement de paquet annule les appels en cours ;
- au redémarrage, chaque paquet installé non réservé est recomposé. Un paquet illisible ou dont la clé n’est plus reconnue reste visible mais indisponible. La liste `MOSAUNE_PROVIDERS` ne concerne que les adaptateurs approuvés.

**Protections (0.0.106), pour tous les paquets fournisseurs :**
- un module appartient durablement à un seul fournisseur (`provider_modules`). Dans la transaction d’écriture, l’installateur refuse un module lié à un autre fournisseur, ou déjà inscrit au registre sans lien. Le profil générique refuse en plus `mosaune.*` ;
- une mise à jour ou une restauration qui ajoute ou modifie une adresse de source retire l’accord réseau. Sur l’adaptateur générique, depuis la 0.0.131, ce retrait vise la seule source concernée (voir ci-dessous) ; un adaptateur approuvé garde la règle d’origine (accord entier retiré) ;
- l’accord conservé après un retrait ne couvre jamais une réinstallation (0.0.107) : une installation sans paquet en place démarre toujours sans accès réseau.

**Accords par source (E3 lot 3, 0.0.131) :**
- l’accord du module (`metadata.http.v1/get`) reste l’interrupteur général ; chaque source déclarée par `transport.sources` reçoit en plus son propre accord. Une source sans accord n’est jamais contactée (refus avant le réseau et le cache), les autres fonctionnent ;
- l’accord d’une source couvre ses destinations au moment de l’accord : adresse de base, redirections et domaines de redirection, chacun avec son rôle (`provider_source_consents`). Une mise à jour garde l’accord si les destinations restent incluses (identiques ou moins nombreuses) et le réduit à celles-ci ; une source nouvelle ou élargie attend un accord ;
- `GET /api/v1/extensions/{module}/authorizations` ajoute `sources` : `id`, `destinations`, `granted`. `PUT` accepte `sources`, la liste exacte des sources accordées (identifiants déclarés, sans doublon, vide sans l’interrupteur). Ce champ est obligatoire pour accorder l’interrupteur d’un module qui déclare des sources : une liste absente ne vaut jamais accord de toutes les sources ; un retrait n’en a pas besoin. Champs inconnus refusés, révision contrôlée ; une mise à jour qui change les sources déclarées change la révision, comme toute réinstallation ; la lecture se fait sous le verrou des changements de paquet et l’écriture refuse (409) des sources qui ne sont plus celles du paquet installé (#24) ;
- retirer l’accord d’une source arrête tous les appels en cours du module ;
- l’aperçu d’une mise à jour nomme les sources qui attendront un accord (`pendingSources`) ; la carte affiche « Source en attente d’accord » (`runtime.sourceAccess`) ;
- migration (schéma 55) : un module qui avait l’accord reçoit l’accord de toutes les sources de son paquet installé ; sans accord, aucune.

Preuve : `server/provider_source_consents_test.go`.

Preuve : `server/provider_package_host_test.go`, avec le module réel et le manifeste de `extension-kit/examples/provider`, servi par une source fictive locale.

## Installateur générique des paquets — 0.0.103

`providerPackageHost` (`server/provider_package_host.go`) fournit à tout adaptateur la gestion de ses paquets signés :
- une ligne `provider_packages` par fournisseur, avec la version précédente ;
- la vérification de la signature selon une liste explicite de clés de confiance (`trustedKey`). Par défaut, seule la clé officielle est reconnue ; ajouter un dépôt n’ajoute aucune clé ;
- les règles communes `packageformat.ValidateCommon`, puis le profil de l’adaptateur (`packageformat.Validator`, nommé par `adapter`) ;
- un test de démarrage `system.health.v1` qui doit renvoyer la version du module **et** l’identité du fournisseur ;
- l’enregistrement atomique du registre, des réglages (sous l’identité du module) et des autorisations. Une mise à jour n’accorde jamais un accès refusé.

`install` contrôle l’état attendu, démarre le candidat, puis relit cet état dans la transaction d’écriture, avant toute modification (0.0.104) : un changement concurrent annule l’opération. `uninstall` accepte un traitement complémentaire dans la même transaction, par exemple pour conserver des réglages encore utilisés. L’adaptateur garde seulement son identité, son profil et la gestion de son moteur.

## Références d’images — 0.0.84

Un adaptateur approuvé peut implémenter `ImageReferenceProvider.ImageReferenceKinds(ref string) []string` pour exposer ses images par `GET /api/v1/metadata/images/{provider}?ref=…`. Cette méthode doit être pure, rapide et sans entrée/sortie : elle valide une référence opaque et renvoie ses types de médias autorisés. Une liste vide refuse la référence. Elle ne télécharge rien ; `Artwork` reste responsable de l’obtention des octets via les transports autorisés et bornés du fournisseur.

Le serveur limite la référence à 600 octets et la liste à 16 types, sans doublon ni type absent de `Info().Kinds`. Il faut au moins un même type autorisé à la fois par la composition et par le compte. Ces contrôles précèdent toute consultation du cache : un cache existant ne contourne pas une référence devenue invalide ni les permissions. L’inventaire expose `imageReferences`, calculé depuis l’interface réellement implémentée, sans se fier à une valeur déclarée dans `Info()`.

Le cache partagé conserve son fonctionnement : index par fournisseur et référence, images normalisées en JPEG, taille bornée, réponses privées et maintien des images déjà stockées lorsque le fournisseur est désactivé. Une image manquante ne déclenche alors aucun appel au fournisseur. Le cycle de vie invalide les réponses en cours et empêche leur mise en cache après désactivation, même si l’adaptateur ignore l’annulation.

TMDB accepte ses chemins d’affiches et références `yt:` validées pour Films/Séries. MusicBrainz réutilise la validation `VisualQuery` du contrat musical pour les éditions, groupes d’éditions et fichiers Commons. Un autre adaptateur peut définir une grammaire différente sans changer le routeur. La déclaration de ce contrat ne constitue pas une autorisation réseau et n’ajoute pas de chargeur de code natif téléchargé.

## Correction d’association musicale — 0.0.83

Le contrat facultatif `AlbumMatchProvider.MatchAlbums(context.Context, credential, AlbumMatchQuery)` reçoit `title`, `artist`, `id` et `page`. Le titre et l’artiste sont limités à 250 octets, l’identifiant à 200, les pages à 1–50. Sans identifiant, le titre doit contenir au moins deux octets. L’adaptateur valide ses propres identifiants et liens ; il renvoie `errAlbumMatchInput` pour une saisie invalide, sans accès réseau arbitraire.

Le résultat `AlbumMatchResult` contient une `DiscoveryPage` (20 résultats maximum, pages entre 1 et 50) et `Detailed`. Ce dernier permet de remplacer un résumé déjà en cache par les informations complètes d’une édition, notamment ses pistes. Le serveur impose l’identité du fournisseur sélectionné, conserve les œuvres dans le stockage commun et vérifie le cycle de vie avant chaque écriture et avant de livrer les résultats.

`POST /api/v1/music/matches/{provider}` exige l’accès musical, une famille musicale autorisée et un fournisseur chargé prenant en charge ce type. Il ne choisit jamais une autre source à sa place. L’inventaire des fournisseurs expose `albumMatches`, calculé depuis l’interface effectivement implémentée. La fenêtre de correction sélectionne les sources activées, configurées et disponibles ; s’il y en a plusieurs, l’utilisateur choisit explicitement.

L’ancienne route `POST /api/v1/music/matches` reste un alias MusicBrainz déclaré dans son adaptateur. La validation de ses liens `/release/` et sa recherche d’éditions ne résident plus dans le routeur commun. L’association finale conserve la route et les contrôles existants sur les bibliothèques ; elle n’altère pas les fichiers locaux. Ce contrat concerne les adaptateurs hôtes approuvés, pas le chargement de code natif arbitraire.

## Profils et identification d’artistes — 0.0.82

L’inventaire `GET /api/v1/metadata/providers` expose `profiles`, `resolveArtists` et `available`. Le serveur calcule ces capacités depuis les interfaces `ProfileProvider` et `ArtistResolver` réellement implémentées ; une valeur annoncée par `Info()` ne suffit pas. L’identification requiert également les profils et le type `music`. L’interface retient les fournisseurs activés, configurés et disponibles. Plusieurs sources impliquent un choix explicite, sans préférence fondée sur leur nom.

`POST /api/v1/people/{provider}/resolve` reçoit `{ "name": "…" }` et renvoie les candidats `Contributor`. Cette opération musicale exige les permissions correspondantes, même si le fournisseur propose aussi des films. Son appel utilise `beginProvider`, puis `providerCommit` avant de livrer le résultat. Désactiver puis réactiver le fournisseur ne rend pas une ancienne réponse valide. Le client conserve le fournisseur des candidats et utilise ensuite `GET /api/v1/people/{provider}/{id}?page=…`.

Les liens de profils déjà identifiés gardent leur fournisseur. Sans source d’identification disponible, les albums locaux de l’artiste restent affichés. Cette étape ne généralise pas encore la correction d’association musicale, la route des images, ni le chargement d’adaptateurs natifs depuis un dépôt.

## Distribution depuis un dépôt — 0.0.81

Pour recevoir des paquets depuis un dépôt, un adaptateur implémente `providerRepositoryManager` en plus du contrat de gestion. Sa méthode `repositoryPackageIDs()` déclare les identifiants exacts des paquets acceptés, au maximum 128, sans doublon. Cette déclaration appartient au code hôte approuvé ; le catalogue distant ne peut pas l’ajouter ni la remplacer. Un gestionnaire local qui ne déclare pas cette capacité reste utilisable par import local.

Le schéma du dépôt ne change pas. Pour une entrée `kind: provider`, Mosaune cherche un seul adaptateur chargé qui déclare son `id`. Aucun résultat ou plusieurs résultats bloquent le téléchargement. Il n’y a ni repli TMDB, ni premier résultat choisi arbitrairement. Une fois le fichier téléchargé, son empreinte est vérifiée, puis `parseProviderPackage` assure la vérification propre à l’adaptateur. Le manifeste vérifié doit correspondre à l’identifiant, la version, le nom, l’éditeur, la description et la version minimale annoncés dans le dépôt.

`GET /api/v1/extension-repositories` fournit `providerBindings` (`packageId`, `providerId`, `name`) et les versions installées des gestionnaires chargés. La réponse au téléchargement porte `X-Mosaune-Package-Provider`, produit par le serveur après résolution et validation. L’interface vérifie ce destinataire puis utilise les routes nommées de l’adaptateur pour l’aperçu et l’installation. Ces opérations revalident le fichier et l’état attendu ; télécharger un paquet ne l’installe pas.

Le test de référence utilise un second adaptateur et un format de test signé avec une autre clé. Il couvre le parcours de dépôt jusqu’à l’installation, l’inventaire des versions, les permissions, le refus avant accès réseau, les métadonnées trompeuses et une signature invalide malgré une empreinte correcte. TMDB conserve son propre format et sa clé ; les anciens catalogues restent compatibles.

## Cartes et réglages des fournisseurs — 0.0.80

`GET /api/v1/metadata/provider-management` renvoie aux administrateurs les fournisseurs effectivement chargés, leurs états et leurs commandes disponibles : `activation`, `packages`, `runtimeControl` et `configurationOwner`. Ces capacités proviennent des interfaces implémentées par l’adaptateur approuvé, jamais d’une simple déclaration dans un paquet. Sans fournisseur, la liste est vide et les autres réglages restent accessibles.

L’interface utilise ces descriptions pour construire les cartes et un même composant de détail. Elle charge l’état d’un paquet uniquement quand sa fiche est ouverte ; une erreur de ce paquet n’empêche pas l’affichage des autres extensions. Le formulaire de configuration existant est relié par son propriétaire, sans identifiant TMDB dans la page Extensions. Le sélecteur d’import local présente les adaptateurs qui savent vérifier et installer des archives ; changer de fournisseur annule l’aperçu précédent.

Pour une commande d’exécution distincte de l’activation globale, implémenter `providerRuntimeManager` : `providerRuntime()` retourne les états publics et `setProviderRuntime(ctx, enabled)` applique la transition contrôlée. La route administrateur `PUT /api/v1/metadata/providers/{id}/runtime` exige un booléen `enabled` explicite. L’adaptateur reste responsable de ses transactions, de l’annulation des appels et du refus d’une activation impossible. TMDB réutilise sa logique existante ; son ancienne URL est conservée comme alias.

L’état d’exécution utilise les clés communes `installed`, `enabled`, `safeMode` et `serviceAccess` lorsqu’elles sont pertinentes. Les fournisseurs sans commande propre sont affichés sans interrupteur fictif. MusicBrainz ne reçoit pas de nouveaux boutons d’installation : ses composants restent gérés dans la famille Musique.

Cette étape généralise les cartes, fiches, formulaires et imports locaux. Le catalogue distant conserve son parcours de distribution pilote ; elle ne change pas le format signé TMDB et ne charge pas automatiquement un adaptateur natif téléchargé.

## Gestion des paquets fournisseurs — 0.0.79

Un adaptateur approuvé peut implémenter `metadataPackageProvider` pour proposer le cycle de vie de ses paquets. Le routeur commun ne connaît ni sa base de données, ni sa clé de signature, ni son identifiant de fournisseur. Il applique l’authentification, la restriction administrateur, la limite de 9 Mio, la confirmation de l’empreinte du fichier, la sérialisation des mutations et les réponses communes.

L’adaptateur assure la vérification cryptographique, la compatibilité du manifeste avec son moteur et Mosaune, les contrôles de versions, la persistance atomique et la gestion du programme chargé. Les contrôles de l’état attendu doivent être refaits à la mutation : un aperçu n’accorde aucune autorisation et ne réserve aucune version. Une restauration doit vérifier les empreintes de la version actuelle **et** de la version précédente. Le retrait ne doit pas effacer les médias ni les données communes consommées par d’autres composants.

API administrateur, `id` étant l’identifiant de l’adaptateur chargé :

| Méthode | Chemin | Fonction |
| --- | --- | --- |
| GET | `/api/v1/provider-packages` | Adaptateurs qui implémentent réellement le contrat |
| GET | `/api/v1/provider-packages/{id}` | Paquet installé, version précédente et état |
| POST | `/api/v1/provider-packages/{id}/preview` | Vérification d’une archive envoyée dans le corps |
| POST | `/api/v1/provider-packages/{id}/install` | Installation avec `X-Mosaune-Package-Checksum` et `X-Mosaune-Previous-Checksum` |
| POST | `/api/v1/provider-packages/{id}/rollback` | Restauration avec JSON `checksum` et `previousChecksum` |
| DELETE | `/api/v1/provider-packages/{id}` | Retrait avec JSON `checksum` |

Les anciennes URL `/preview` et `/install` sans identifiant restent des alias TMDB vers les mêmes contrôles. L’URL historique `/example` reste réservée aux exemples TMDB. Les exemples signés et la lecture de la version précédente appartiennent désormais à cet adaptateur, pas au routeur commun. Un fournisseur absent ou sans contrat de paquets renvoie 404 ; un compte ordinaire reste refusé avant tout appel à l’adaptateur.

Les tests couvrent un deuxième adaptateur simulé, l’isolation des fournisseurs, les permissions, les aperçus sans mutation, les échecs et états périmés, ainsi que de vrais paquets signés TMDB sur les nouvelles URL. Le format signé `packageformat` reste le format pilote TMDB ; cette étape ne prétend pas fournir un chargeur natif universel ni terminer les écrans spécifiques des fournisseurs.

## Composition au lancement — 0.0.78

`-providers tmdb,musicbrainz` sélectionne les adaptateurs hôte à construire, dans cet ordre. `-providers none` n’en construit aucun. La variable `MOSAUNE_PROVIDERS` fournit la valeur par défaut ; une option explicite est prioritaire. Identifiants inconnus, doublons et éléments vides sont refusés avant ouverture du catalogue. Sans configuration, les deux adaptateurs habituels restent chargés.

Pour une installation de développement minimale, dans un **nouveau dossier dédié** :

```sh
./mosaune -data-dir ./minimal-data -providers none -initial-media none -initial-home=false
```

Remplacer `./mosaune` par le nom de l’exécutable téléchargé. Le code de configuration affiché au démarrage permet de créer l’administrateur. Les comptes, paramètres et gestionnaire d’extensions restent accessibles ; Musique peut ensuite être préparée avec ses composants locaux, sans fournisseur en ligne.

Le filtre `-providers` s’applique à **chaque lancement**, contrairement aux options `-initial-media` et `-initial-home`, qui ne réinstallent rien dans une base existante. Omettre un adaptateur conserve ses paquets, clés et choix enregistrés. Pour utiliser ensuite ce fournisseur, le réinclure au prochain démarrage et installer/activer son paquet si nécessaire : le retour d’un adaptateur ne réinstalle pas silencieusement un paquet absent.

`node scripts/test-minimal.mjs [chemin-exécutable]`, après construction, vérifie ce parcours sur un catalogue temporaire : création administrateur, installation de Musique seule, paramètres et redémarrage. Le script n’utilise aucun média personnel et ne publie ni code de configuration ni session.

Les fabriques sélectionnables restent des adaptateurs hôte approuvés dans `suppliedMetadataProviders`. Cette option ne charge pas de code Go arbitraire depuis un dépôt et ne retire pas les programmes embarqués du binaire.

## Dépendance à un composant sélectionné — 0.0.77

Un adaptateur hôte peut implémenter moduleBackedProvider et retourner providerModuleBinding (catalogue, emplacement). Le lien vise l’emplacement et suit le choix enregistré, pas l’identité d’un éditeur. MusicBrainz utilise music-results ; un autre adaptateur peut utiliser un autre emplacement sans modifier le mécanisme commun.

providerModuleAvailable consulte la sélection, la présence du paquet et son activation dans le registre, ainsi que le mode de secours. Ce contrôle léger ne charge pas le programme en mémoire ; son intégrité est vérifiée à l’ouverture effective de l’opération. Une erreur de lecture rend le service indisponible. La liste des fournisseurs et les appels de découverte reflètent ce statut.

beginProvider acquiert une opération du cycle de vie des exécutables et conserve le descripteur et le programme sélectionnés. Les appels imbriqués pour le même lien réutilisent ce contexte ; ils ne libèrent pas l’opération extérieure. Mélanger deux liens différents dans une même opération est refusé. Le décodage musical utilise cet instantané plutôt que de rouvrir une sélection susceptible de changer.

providerCommit protège l’enregistrement final avec le verrou de ce cycle de vie, puis l’éventuel état propre au fournisseur. Le verrou doit être acquis avant toute transaction SQL et relâché après sa validation. Désactivation, retrait, remplacement ou arrêt invalident les appels existants ; réactiver le paquet ne réactive pas leurs anciens contextes. Les méthodes sans liaison et les fournisseurs à cycle de vie propre conservent leur comportement.

Les adaptateurs et leurs connexions HTTP restent disponibles dans la composition hôte pour prendre en charge les installations ultérieures. Les programmes lourds ne sont ouverts qu’à la demande. Le contrat n’autorise aucun programme invité à accéder directement à SQL ni à déclarer des destinations réseau arbitraires. Les fournisseurs autonomes et la composition minimale complète restent à finaliser.

## Installation initiale des adaptateurs — 0.0.75

La fabrique peut déclarer InstallDefault(context.Context, *sql.Tx) error. Ce contrat appartient au code hôte approuvé ; aucun programme invité ne reçoit la connexion SQL. La composition officielle attribue cette fonction à TMDB ; MusicBrainz n’a pas de paquet initial à installer par ce mécanisme.

Sur une base neuve, provider_bootstrap enregistre les identifiants avant les migrations. Les anciennes étapes créent leurs tables mais reportent le provisionnement TMDB. Après les migrations, tous les installateurs sélectionnés et le marqueur completed sont validés dans une seule transaction (schéma 51). Un installateur doit utiliser la transaction reçue et éviter les effets externes irréversibles. Échec ou interruption conservent la sélection pour la reprise ; une fabrique manquante, un doublon ou un enregistrement illisible échoue sans installation partielle. Une nouvelle valeur par défaut n’est pas ajoutée à une reprise.

Une composition initiale vide reste vide après réouverture avec les fabriques officielles. Les bases existantes gardent leur parcours historique et leurs choix, sans rejouer les installateurs. Les paquets retirés ne réapparaissent pas. L’installation manuelle d’un fournisseur absent ne reçoit pas automatiquement les accès accordés à la composition officielle initiale.

Cette étape ne fournit pas encore de sélecteur utilisateur au premier démarrage. Les familles médias et leurs migrations ne suivent pas encore toutes ce contrat ; un catalogue sans fournisseur n’est donc pas un noyau entièrement vide.

## Composition des adaptateurs hôte — 0.0.74

Le catalogue reçoit une liste de fabriques identifiées (metadataProviderFactory). La liste officielle se trouve dans provider_composition.go ; les réglages privés de démarrage sont dans les adaptateurs. Le contrat metadataProviderRuntime complète MetadataProvider avec StartMetadataProvider(context.Context) et CloseMetadataProvider() error. Ces fonctions appartiennent au code hôte approuvé, pas à un programme invité pouvant accéder au catalogue ou à sa base.

Avant toute création, la composition vérifie les identifiants, les doublons et les constructeurs. Un constructeur retournant une instance partielle avec une erreur doit la rendre refermable. Une erreur de démarrage, une annulation ou une identité différente entraîne la fermeture de toutes les instances créées, en ordre inverse. Les erreurs initiales et de fermeture sont conservées. La liste n’est exposée aux requêtes qu’une fois tous les adaptateurs démarrés ; les adaptateurs ne doivent pas consulter une composition partiellement publiée. Un constructeur reste responsable des ressources qu’il ne retourne pas.

La fermeture du catalogue annule d’abord les appels des composants partagés, puis ferme les adaptateurs en ordre inverse avant la base. TMDB annule également ses contextes fournisseurs et interdit définitivement de nouvelles opérations sur cette instance ; aucune préférence persistante n’est changée. Les appels MusicBrainz relèvent du moteur partagé de reconnaissance, annulé avant fermeture ; son adaptateur libère les connexions HTTP inactives.

openCatalogWithProviders permet de tester une composition vide ou de remplacement. L’ouverture habituelle conserve TMDB et MusicBrainz. Depuis 0.0.75, l’installation initiale suit le contrat décrit plus haut. Ce point d’entrée interne ne signifie ni noyau seul achevé, ni chargement de fournisseurs arbitraires depuis GitHub, ni nouvelle option utilisateur.

## Présentation dans la recherche — 0.0.25

Le champ facultatif `presentation` traverse les fiches normalisées et les contrats du moteur. Le type affiché, les mots-clés et les proportions ne sont pas codés en dur dans le renderer. Voir le [contrat et l’exemple Jeu/Console](../../extension-kit/presentation/v1/README.md).

## Cycle de vie hôte — 0.0.24

L’activation du fournisseur est indépendante du choix natif/Wasm. Le pilote TMDB expose `PUT /api/v1/metadata/providers/tmdb/state` (administrateur, corps `{ "enabled": false }`). La liste des fournisseurs expose `enabled`, distinct de `configured`.

Le contrat interne facultatif `lifecycleProvider` fournit un état et des contextes annulables appartenant à l’hôte. Une opération complète garde son contexte jusqu’à la persistance ; les écritures finales utilisent `providerCommit` avant toute transaction SQL. La désactivation annule les contextes existants ; une réactivation ne les ressuscite pas. Les invités Wasm ne peuvent pas modifier cet état.

La désactivation ne supprime ni les données communes ni les secrets. Les images déjà enregistrées restent consultables, même si la référence de cache a expiré. Aucun téléchargement d’image manquante n’est effectué. Les limites de stockage restent appliquées. Les autres fournisseurs ne sont pas arrêtés. Ce contrat ne remplace pas encore le cycle générique de désinstallation des futurs paquets.

# Fournisseurs de métadonnées — contrat initial v1

> **État actuel 0.0.19 :** le programme TMDB peut être installé et actualisé depuis une archive signée indépendante du serveur. [Guide](../archive/versions/ESSAYER-LES-FOURNISSEURS-019.md), [contrat](../../extension-kit/PAQUETS-FOURNISSEURS.md). Le catalogue et les clés restent gérés par l’hôte ; les opérations d’images et de suggestions spécialisées demeurent natives. Les notes précédentes ci-dessous sont historiques.


> État actuel 0.0.17 : recherche et fiches riches TMDB peuvent passer par le module WASI. Nouvelle capacité facultative metadata.video-details.v1, données validées puis remises au catalogue commun. Images et suggestions spécialisées restent intégrées. Activation : Réglages → Extensions → TMDB. Les notes 0.0.16 ci-dessous sont historiques.


> Mise à jour du 15 octobre 2026 : Mosaune 0.0.16 relie maintenant la recherche TMDB au [kit d’extensions](../../extension-kit/README.md), avec un service réseau contrôlé par l’hôte. Activation facultative dans les paramètres ; mêmes associations et même cache. [Essayer](../archive/versions/ESSAYER-TMDB-EXTENSION.md) · [Contrat des services hôte](../../extension-kit/SERVICES-HOTE.md). Les fiches riches et images utilisent encore les contrats intégrés ci-dessous. L’installateur de fournisseurs exécutables reste à faire.

Décision du 10 octobre 2026, à la demande du porteur du projet : les fournisseurs sont séparés des modules de lecture. Un fournisseur pourra couvrir plusieurs médias, et plusieurs fournisseurs pourront couvrir un même média.

## Disponible en 0.0.4

Le contrat `MetadataProvider`, défini dans metadata_provider.go, comporte quatre opérations :

| Opération | Responsabilité |
|---|---|
| Info | Identifiant, nom, version du contrat, médias pris en charge, besoin de clé, domaines réseau déclarés et attribution |
| Search | Recherche d'une œuvre depuis un titre, un type et éventuellement une année |
| Details | Fiche normalisée depuis un identifiant opaque et, si pertinent, une saison et un épisode |
| Artwork | Octets d'une image référencée par le fournisseur, avec accès au secret si nécessaire |

Les identifiants externes sont des chaînes associées à leur fournisseur. TMDB convertit les siens en nombres dans son adaptateur ; le noyau n'impose pas ce format aux autres fournisseurs.

Le noyau conserve les clés, le catalogue, les images normalisées, la provenance des champs et les choix de correspondance. Les tags locaux sont extraits séparément. Une sélection manuelle n'est pas remplacée par l'identification automatique. Une modification du fichier invalide sa fiche précédente.

Les écrans de recherche obtiennent la liste des fournisseurs via l'API. Un fournisseur sans clé peut fonctionner directement.

**Réglages déclarés (0.0.86).** Un adaptateur qui implémente `MetadataConfigurationProvider` annonce `configurationOwner` dans `GET /api/v1/metadata/providers`. L'écran « Affiches et fournisseurs » affiche alors le formulaire générique de `GET/PUT /api/v1/extensions/{owner}/configuration` : titre, description, étapes, liens et champs viennent du schéma signé du paquet (`settings.json`), pas d'un écran propre au fournisseur. Sans schéma disponible, l'écran indique que le formulaire manque au lieu d'afficher un champ de clé par défaut.

L'ancienne route `PUT/DELETE /api/v1/metadata/providers/{provider}` (`{ "secret": "…" }`) reste pour compatibilité. Elle refuse une valeur vide (le retrait passe par `DELETE`), applique les règles du **seul** champ secret déclaré par le fournisseur (longueurs, format `token`) et enregistre la clé dans ce champ par la liaison du fournisseur (conflit 409 si son paquet a changé) ; plusieurs secrets ou un schéma indisponible sont refusés, sans emprunter les limites d'un autre fournisseur. Un adaptateur sans schéma garde des bornes génériques (non vide, 2048 caractères, sans espace). Les réglages des connecteurs Radarr/Sonarr restent réservés à leur capacité partagée (`acquisitionconfig.ReservedOwner`). Le logo d'attribution TMDB du pied de page reste spécifique.

TMDB est le seul fournisseur livré. Un second fournisseur factice dans les tests vérifie le remplacement sans changement des routes ou du catalogue, avec des identifiants d'œuvres non numériques.

## Capacité facultative de découverte — 0.0.6

Un fournisseur peut aussi implémenter `DiscoveryProvider.Discover(ctx, secret, query)`. `DiscoveryQuery` porte le type de média, la page et soit un titre à rechercher, soit un identifiant d'œuvre servant de point de départ. `DiscoveryPage` retourne les fiches légères et le nombre de pages. Le noyau annonce automatiquement `discovery: true` dans la description du fournisseur. Le contrat de métadonnées v1 reste inchangé et un ancien fournisseur fonctionne sans cette capacité.

TMDB est le premier adaptateur : recherche films/séries et recommandations par œuvre, langue française, 20 résultats par page, 50 pages maximum. Les identifiants des autres fournisseurs restent opaques. La déduplication combine fournisseur, type et identifiant ; elle ne fusionne pas deux fournisseurs par titre.

Les œuvres et leurs choix utilisateur sont séparés des fichiers dans la table `works` (migration SQLite v4). Le noyau conserve favoris et À voir, calcule la disponibilité depuis les fichiers identifiés et disponibles, normalise les images et protège l'accès aux modules désactivés. Les affiches passent par un proxy local à partir de références fournisseur enregistrées ; aucun URL arbitraire n'est accepté du navigateur. Une panne de fournisseur n'efface pas les listes. Pas de nouvelle dépendance ni de moteur de recommandation local.

Tests : fournisseur de découverte factice avec identifiants opaques, coexistence avec le fournisseur v1 sans découverte, cache, pagination TMDB simulée, erreurs, disponibilité, conservation des listes et masquage du module vidéo. Le fournisseur est toujours du code intégré de confiance ; cette interface ne crée pas encore un système de plugins isolés et installables.

## Ajouter un fournisseur aujourd'hui

Depuis 0.0.7, deux autres capacités facultatives existent : `ShelfProvider.Shelf` pour les sélections éditoriales/sorties, et `ProfileProvider.Profile` pour les personnes et leurs œuvres, avec pagination. Le noyau filtre les types selon les modules activés. Les identifiants restent propres au fournisseur.

MusicBrainz est un deuxième fournisseur réel, sans clé, limité ici aux éditions musicales. Les requêtes JSON sont bornées à 2 Mio, espacées d'au moins 1,1 seconde et mises en cache 24 heures ; images via Cover Art Archive, redirections HTTPS limitées aux hôtes Archive.org attendus. Catalogue partagé avec TMDB, images normalisées et protégées par les mêmes limites. Les métadonnées MusicBrainz enrichissent une œuvre associée explicitement, sans remplacer les tags du fichier. Tracklist limitée à 200 pistes ; les albums et rééditions sont distingués par identifiant d'édition. Le débit limite et les erreurs externes ne bloquent pas les fichiers locaux.

Les sélections TMDB sont mises en cache six heures ; les autres requêtes TMDB conservent le cache sept jours. Les classements retournés ne sont pas présentés comme des recommandations calculées à partir de tous les goûts de l'utilisateur.

1. Implémenter le contrat dans un fichier Go séparé. Borner les lectures, requêtes, délais et caches ; ne jamais renvoyer de clé dans les erreurs.
2. L'ajouter à `catalog.providers` dans openCatalog. Le premier fournisseur configuré compatible est choisi pour l'identification automatique ; les recherches manuelles permettent de choisir le fournisseur.
3. Ajouter les tests de correspondance, d'erreurs et d'attribution, puis recompiler Mosaune.

Cette procédure exige encore une compilation. Les fournisseurs intégrés sont du code de confiance exécuté dans le serveur. Les domaines déclarés décrivent leurs besoins ; ils ne constituent pas un confinement. L'adaptateur TMDB fixe actuellement ses hôtes et refuse les redirections et chemins d'images arbitraires.

## Prévu pour les extensions installables

- [ ] Manifeste : identifiant, version, compatibilité du contrat, médias et permissions.
- [ ] Installation/activation/désactivation sans recompilation ; désinstallation sans perte des fiches conservées.
- [ ] Processus isolé ou autre solution mesurée sur ARM64, quotas et accès réseau limité ; aucun accès direct aux médias ou au catalogue.
- [ ] Ordre des fournisseurs et repli explicite, protection des corrections manuelles.
- [ ] Configurations plus riches, protection et rotation des secrets.
- [ ] Évolution versionnée du modèle pour personnes, albums, livres et éditions.
- [ ] Tests de compatibilité publiés, contrôle des paquets, retour arrière et magasin communautaire.

Cette livraison prépare l'extension du code. Elle ne livre pas encore le magasin de plugins, leur installation à la volée ni leur isolation.

## Compléments 0.0.8

Le modèle accepte des images de personnes, saisons et miniatures de bandes-annonces. ArtistResolver est une capacité facultative de recherche de personnes par nom. La recherche d’édition précise utilise actuellement MusicBrainz ; un futur second fournisseur musical nécessitera de généraliser ce point d’entrée. Les plugins installables restent différés.

Les références d’images natives sont validées avant réseau : chemins TMDB, clés YouTube de onze caractères, UUID MusicBrainz et noms Commons JPEG/PNG. Les réponses Commons déterminent les URL HTTPS autorisées sur upload.wikimedia.org ou thumb.wikimedia.org ; les crédits restent du texte, pas du HTML exécuté. Les anciennes redirections HTTP Archive.org sont mises à niveau vers HTTPS, jamais exécutées en HTTP. Les JSON Commons/Wikidata sont bornés et cachés sept jours ; images normalisées dans le cache partagé, échecs dix minutes.


## Cadrage du 13 octobre 2026

La demande utilisateur détaille désormais modules média, fournisseurs, connecteurs et extensions d’interface/langue, droits des comptes, catalogue officiel et dépôts GitHub tiers. Voir [Roadmap actuelle](../ROADMAP.md). À la désinstallation, les données exclusives du fournisseur sont retirées ; les fiches incorporées au catalogue du module média et les ressources encore référencées sont conservées. Ce périmètre est planifié, pas implémenté par le contrat Go actuel.


## Capacité d’affiches alternatives — 0.0.12

PosterProvider.Posters fournit une liste de références, langues et dimensions pour une œuvre. TMDB est le premier adaptateur. Le noyau vérifie que le choix appartient à cette liste, télécharge et normalise les octets puis conserve la correction dans un stockage durable indépendant du cache du fournisseur. Le contrat est facultatif : un ancien fournisseur fonctionne sans proposer d’alternatives. Cette capacité Go ne rend pas le paquet installable à chaud. Références : [Images TMDB](https://developer.themoviedb.org/reference/movie-images), [langues des images](https://developer.themoviedb.org/docs/image-languages).
