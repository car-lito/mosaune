# Audit E3 — distribution indépendante

Préparé le 30 novembre 2026 sur la base 0.0.102, avant tout code E3. Critère de la [roadmap](../ROADMAP.md) : un paquet externe crédible utilise son format et sa source **sans modification du noyau**, sans chargement natif arbitraire. Critère obligatoire reporté d’E1 : installer un second fournisseur par paquet, enregistrer ses réglages, le mettre à jour puis restaurer sa version précédente, sans perte de clé ni effet sur un autre fournisseur.

Ce document relève l’existant et propose un découpage. Les lots sont des propositions à valider ; les décisions marquées **(propriétaire)** ne doivent pas être devinées.

## Ce qui est déjà générique

- **Contrats exécutables bornés :** moteur WASI (mémoire, durée, taille d’entrée/sortie), registre partagé avec révisions, activation et choix, cycle install / mise à jour / restauration / retrait des composants médias (`recognition_packages`), imports locaux et dépôts GitHub avec empreinte.
- **Capacités de métadonnées :** `metadata.search.v1` et `metadata.details.v1` (`extension-kit/capabilities/metadata/v1`), identifiants (`IDENTIFIERS.md`), découverte déclarée, présentation.
- **Réglages :** formulaires déclarés par schéma et secrets protégés (E1), conservation entre versions prouvée.
- **Transport :** profil v1 déclaré (sources, URL de base, tailles, délais, cadence, cache) appliqué par `provider_http.go`. Contrôle des destinations à chaque redirection. Utilisé par TMDB 0.7.0 et le composant Musique.
- **Routeur commun des paquets fournisseurs** (`provider_packages_http.go`, 0.0.79) et liaison aux dépôts par identifiants déclarés (0.0.81), testés avec un second adaptateur simulé et une autre clé.
- **Cycle de vie :** `beginProvider` / `providerCommit`, annulation à la désactivation, aucun repli caché.

## Ce qui reste propre à un fournisseur ou fixé par l’hôte

| Où | Constat | Effet sur le critère |
|---|---|---|
| `provider_packages.go` | Stockage, vérification, installation, restauration et retrait écrits pour la ligne `id='tmdb'`. Une seule clé de confiance (`resources.ProviderPublicKey`). Test de démarrage qui exige `provider == "tmdb"`. | Bloque le critère obligatoire : un second fournisseur ne peut pas être installé par ce parcours. |
| `provider_tmdb_extension*.go`, `provider_tmdb_*.go` | Le programme TMDB est en WASI, mais sa liaison à l’hôte est du Go propre à TMDB : grammaire des chemins, adresses d’images, clés YouTube, conversion des fiches. | Un nouveau fournisseur demanderait du Go dans le noyau. |
| `provider_musicbrainz*.go` | Adaptateur Go natif embarqué. Le décodage est déjà dans le composant Musique (WASI), le transport est déclaré. | À classer : primitive hôte approuvée ou adaptateur à déplacer **(propriétaire)**. |
| `provider_composition.go` | Liste des fabriques approuvées (`tmdb`, `musicbrainz`) compilées dans le binaire. | Normal pour du code natif ; un fournisseur externe doit passer par un adaptateur générique, pas par cette liste. |
| `extension-kit/acquisitionconfig` (`connectors`) et `acquisition_arr.go` | Connecteurs Radarr/Sonarr fixés par l’hôte ; transport HTTP natif dédié. | Un connecteur tiers est impossible sans modifier le noyau. |
| `provider_authorizations.go`, `provider_tmdb_authorizations.go` | Autorisations réseau rattachées aux fournisseurs connus. | Pas d’attribution générique par source déclarée. |
| Imports de composants médias | Format local **sans signature** ; seule réserve : préfixe `mosaune.*`. | Confiance des éditeurs à définir. |
| Limites | Bornes par moteur et par appel. Pas de budget global (moteurs simultanés, mémoire totale, cache ou stockage par extension). | Exigé par E3. Budget commun d’exécution en 0.0.139 (lot 5a). Part du cache réseau par fournisseur et outil de mesure en 0.0.142 (lot 5b). |
| Stockage privé et migrations | Pas de stockage privé par extension. Les mises à jour de composants fournis passent par des migrations écrites dans l’hôte (34–53), une par composant. | Une extension externe ne peut ni stocker ses données ni faire évoluer leur format. |

## Lots proposés

1. **Installateur générique de paquets fournisseurs** (critère obligatoire).
   - `provider_packages` indexé par fournisseur, sans ligne `tmdb` écrite dans le code.
   - Vérification de la signature selon une liste de clés de confiance, pas une clé unique.
   - Test de démarrage générique.
   - Preuve : second fournisseur installé, réglages enregistrés, mise à jour, restauration, retrait ; clés d’un autre fournisseur intactes.
   - Migration des installations TMDB existantes, sans modifier les archives publiées.
2. **Adaptateur hôte générique pour fournisseurs WASI.**
   - Une implémentation de `MetadataProvider` au-dessus de `metadata.search.v1` et `metadata.details.v1`, alimentée par les déclarations du paquet : sources du profil transport, grammaire des références d’images, types servis, réglages.
   - TMDB y est migré ; la liaison Go propre à TMDB est retirée, ou chaque reste est justifié comme primitive.
   - Preuve : un fournisseur externe d’exemple, servi par un serveur de test local, fonctionne sans modifier le noyau.
3. **Autorisations réseau par source déclarée.**
   - Consentement administrateur à l’installation, par source.
   - Une mise à jour qui ajoute une source redemande l’accord ; aucun accord n’est élargi automatiquement.
   - Refus avant tout accès réseau, révocation pendant un appel.
4. **Connecteurs de téléchargement déclarés.**
   - La liste Radarr/Sonarr devient des déclarations du composant de demandes, avec un profil transport.
   - L’hôte garde le transport HTTP borné et les secrets.
   - Preuve : un connecteur de remplacement ou supplémentaire, sans changer `acquisitionconfig`.
5. **Budgets globaux.** Plafonds de moteurs simultanés, de mémoire cumulée, de cache et de stockage par extension. Refus explicite quand un plafond est atteint, mesuré sur ARM64 avant de fixer les valeurs.
6. **Stockage privé et migrations d’extension.**
   - Espace clé-valeur privé par extension, avec quota, sans accès SQL.
   - Version de schéma déclarée, migration exécutée par l’extension dans une transaction de l’hôte.
   - Nettoyage au retrait, sans toucher les données partagées.
7. **Recette E3.** Paquet externe complet (fournisseur, réglages, transport, stockage) publié dans un dépôt d’exemple, installé, mis à jour, restauré, désactivé pendant un appel puis retiré, sur un catalogue neuf.

Ordre proposé : 1 → 2 → 3, puis 4, 5, 6 et 7. Le lot 1 est déjà requis et ne dépend d’aucune décision ouverte, à condition de garder la clé actuelle comme seule clé de confiance par défaut.

## Avancement

- **Lot 1 — installateur générique (0.0.103).** `server/provider_package_host.go` gère, sans nommer de fournisseur :
  - un paquet et sa version précédente par fournisseur ;
  - la signature, vérifiée avec la liste des clés de confiance (par défaut, la seule clé officielle) ;
  - les règles communes du format (`packageformat.ValidateCommon`), puis le profil propre à l’adaptateur (`Validator`) ;
  - le test de démarrage lié à l’identité du fournisseur ;
  - le registre, les réglages enregistrés sous l’identité du module, les autorisations, la restauration et le retrait.
  
  TMDB passe par cet installateur, avec son profil `tmdb.v1` et son retrait qui conserve les réglages encore utilisés par son adaptateur. Preuve (`provider_package_host_test.go`) : un second fournisseur, vrai module WASM signé, passe par les routes normales (aperçu, installation, réglages, mise à jour, restauration, échec du test de démarrage, retrait). Sa clé est conservée et TMDB n’est pas touché. Une clé non reconnue est refusée.
  
  **0.0.104 :** l’état attendu (paquet installé, version précédente) est relu dans la transaction d’écriture, avant toute modification. Une opération concurrente fait donc refuser l’écriture, sans dépendre d’un verrou propre à l’adaptateur.
  
  **Limite (levée en 0.0.105) :** l’adaptateur de ce second fournisseur était un code de test.

- **Lot 2a — adaptateur générique `metadata.v1` (0.0.105).** `server/provider_generic.go` exécute un fournisseur depuis les seules déclarations de son paquet : identité, types servis, module, réglages, sources de transport et source d’images. Le code de test du lot 1 est retiré.
  - Le module ne parle au réseau que par `metadata.http.v1/get` sur une source JSON déclarée ; l’hôte ajoute la clé, borne la requête et le nombre d’appels.
  - Les résultats sont validés par les contrats versionnés, puis recopiés champ par champ ; provenance et adresses d’images sont écrites par l’hôte.
  - Un fournisseur inconnu s’installe par `/api/v1/provider-package-installs/…` et rejoint la composition en pause, accès réseau refusé jusqu’à l’accord de l’administrateur. Il est recomposé au redémarrage.

  Preuve (`provider_package_host_test.go`) : le paquet réel `extension-kit/examples/provider`, signé d’une clé de test, est installé par les routes normales, autorisé, configuré, puis cherché et identifié (fiche, participants, affiche) contre une source fictive locale. Mise à jour, restauration, langue déclarée, désactivation pendant un appel, redémarrage et retrait sont couverts ; TMDB n’est pas touché.

  **0.0.106 (revue) :**
  - chaque module appartient durablement à un fournisseur, et l’installateur refuse toute collision dans la transaction ;
  - une adresse de source nouvelle ou modifiée retire l’accord réseau jusqu’à un nouvel accord. Le lot 3 affinera ce retrait par source.
  - **0.0.107 :** l’accord conservé après un retrait ne couvre pas une réinstallation.

- **Lot 2b — TMDB sur l’adaptateur générique (en cours, Refs #3).**
  - **0.0.108, contrats :** découverte et rangées, personnes, affiches, routes d’identifiants et liens vidéo sont des déclarations du paquet (`minCore` 0.0.108), exécutées par `server/provider_generic_catalogue.go`. Ils sont prouvés avec le paquet d’exemple contre la source fictive.
  - **0.0.109 (revue, #8) :** l’adresse déclarée des bandes-annonces doit placer la clé dans un segment ou une valeur de paramètre, et l’hôte vérifie le domaine final.
  - **0.0.110, module porté :**
    - le programme TMDB n’utilise plus que `metadata.http.v1` ;
    - `tmdb.GenericManifest` le décrit entièrement, avec en plus la version des fiches et le logo d’attribution ;
    - sous une identité d’essai, il donne les mêmes résultats et requêtes que le paquet 0.8.0 exécuté par l’adaptateur TMDB.
  - **0.0.111, migration officielle contrôlée (clé de test) :**
    - l’emplacement TMDB accepte une version `metadata.v1` seulement si elle a une signature officielle, l’identité exacte et la propriété du module ; il change alors d’adaptateur ;
    - les choix sont conservés ; l’accès `metadata.http.v1`, plus large, attend un nouvel accord ;
    - l’outil de fabrication produit et vérifie le paquet générique.
  - **0.0.112 (revue, #9) :** une commande reçue pendant un changement d’adaptateur s’applique à l’adaptateur en service, ou est refusée. **0.0.113 (#10)** : idem pour l’installation, la restauration et le retrait de paquet.
  - **0.0.114, parcours administrateur :** carte, réglages, nouvel accord et restauration sont vérifiés par les routes de l’interface. Un essai dans le navigateur attend le paquet signé officiellement.
  - **À faire :**
    - ~~signer le paquet officiel (propriétaire)~~ : fait, 0.9.0 proposé en 0.0.124 ; recette dans l’interface à faire ;
    - retirer le Go propre à TMDB une fois la compatibilité des installations existantes testée.
- **Lot 2c — MusicBrainz sur l’adaptateur générique (audit du 4 décembre 2026, base 0.0.114).**

  **Déjà extrait.** Le composant `metadata.music-results.v1` (famille Musique, emplacement `music-results`) est un module WASI remplaçable. Il prépare les requêtes MusicBrainz (`plan`), interprète les réponses (`decode`) et pilote les images (`visual` : pochettes Cover Art Archive, portraits MusicBrainz → Wikidata → Commons). Il déclare aussi son profil de transport (`describe-transport`).

  **Encore propre à MusicBrainz dans le serveur ou les contrats :**

  | Où | Constat |
  |---|---|
  | `provider_musicbrainz*.go` | Identité, nom, attribution et domaines écrits en Go. Grammaire des identifiants (`mbID`). Assemblage des fonctions : découverte, œuvres similaires (via l’artiste d’un album), rangée « prochaines sorties » d’un artiste, profil (artiste, discographie, photo et crédits), correspondance d’albums (lecture d’une adresse `musicbrainz.org/release/…`), identification d’artistes. |
  | `music_transport.go` | Les six sources sont fixées par l’hôte (`validateMusicTransport`). La redirection Cover Art Archive → `archive.org` et la liste des redirections permises sont écrites en Go. |
  | `capabilities/musicresults/v1` | Les plans sont validés avec des chemins MusicBrainz (`release`, `artist`) et des sources nommées. Paramètres de l’API Commons et adresses Wikimedia sont fixés dans le contrat. |
  | Composition | `musicbrainz` figure dans la liste des adaptateurs approuvés ; le cache et les adresses d’images portent ce nom. |

  **Écart avec l’adaptateur générique.** `metadata.v1` ne sert que Films et Séries, avec des contrats vidéo. La musique demande d’autres contrats :
  - éditions avec pistes ;
  - correspondance d’albums et identification d’artistes ;
  - profil d’artiste avec photo créditée ;
  - rangée dépendant d’un artiste ;
  - images en plusieurs étapes à travers plusieurs sources, avec des redirections entre origines ;
  - une cadence imposée par la source (1,1 s).

  **Découpage proposé (à valider) :**
  1. **Contrats.** Étendre le profil générique aux fournisseurs musicaux : opérations déclarées, sources et redirections déclarées par source, parcours d’images borné (étapes, durée) comme primitive commune sans nom de source. Preuve avec un paquet d’exemple musical contre une source fictive locale, sans nom de fournisseur dans le serveur.
  2. **Portage.** Construire un paquet fournisseur MusicBrainz à partir du composant existant, puis comparer ses résultats et requêtes à l’adaptateur actuel (comme TMDB en 0.0.110).
  3. **Migration officielle contrôlée.** Choix, activation, accords et version conservés, sur le modèle de l’emplacement TMDB.
  4. **Retrait** de `provider_musicbrainz*.go` et des noms MusicBrainz du contrat `musicresults`, après recette.

  **Décisions du propriétaire (4 décembre 2026), avec les conditions de la revue (#3) :**
  - **Voie A : paquet fournisseur autonome.** Les règles MusicBrainz, Cover Art Archive et Wikimedia vont dans le fournisseur ; la famille Musique garde les contrats et données communs. Le code WASM existant est réutilisé, sans deux moteurs métier en double. Une migration n’écrase jamais un composant de remplacement choisi par l’utilisateur (par exemple `music-results`).
  - **Redirections déclarées par source** dans le contrat de transport versionné, sans nom de fournisseur dans l’hôte. Chaque destination et chaque étape sont contrôlées, la chaîne est bornée, aucun secret ne passe d’une origine à l’autre. Les destinations doivent être couvertes par l’accord ; en ajouter ou en changer retire l’accord concerné. Lien explicite avec le lot 3.
  - **Images en plusieurs étapes : capacité commune** à tout fournisseur qui passe les mêmes contrôles de signature, de déclaration et d’accord, sans clé communautaire par défaut. Étapes, requêtes, durée totale et octets cumulés bornés. Le parcours est annulé, sans écriture tardive, au retrait de l’accord, à la désactivation ou au changement de paquet. Le module garde l’interprétation des réponses et les crédits.

  **Avancement :**
  - **0.0.115 :** redirections déclarées par source (contrat `transport`, contrôle à chaque étape, accord réseau), prouvées avec le paquet d’exemple contre une source fictive locale. MusicBrainz garde sa règle actuelle jusqu’à son portage.
  - **0.0.116 :** parcours d’images en plusieurs étapes, capacité commune `metadata.visual.v1` (bornes, sources déclarées, crédits lus par le module, arrêt au retrait de l’accord, à la désactivation ou au changement de paquet), prouvé de la même façon.
  - **0.0.117 :** contrat `metadata.music-catalog.v1` servi par l’adaptateur générique ; fournisseur musical fictif installé par le parcours normal (édition avec pistes, correspondance, liens, similaires, prochaines sorties, profil avec portrait crédité, identification d’artistes).
  - **0.0.118 (revue, #11–#13) :** capacités annoncées d’après le paquet installé, portrait crédité lié à l’image servie, rangées interprétées d’après leur déclaration ; cause d’expiration du parcours d’images conservée (#14).
  - **0.0.119 (préparation) :** module MusicBrainz bâti sur le code de `music-results`, comparé à l’adaptateur actuel sur une source fictive. Trois questions restent ouvertes : hôtes de stockage d’archive.org, paquet sans réglage, type de sortie.
  - **0.0.120 (#15) :** questions tranchées et contrats complétés (sous-domaines de redirection, configuration sans champ, présentation des éditions). Le vrai manifeste s’installe ; la comparaison couvre les pochettes redirigées et la présentation. La 0.0.121 refuse les suffixes publics (liste maintenue, hors ligne) comme portée de redirection.
  - **0.0.122 (préparation de la migration) :** paquet officiel fabriqué et vérifié par l’outil, accepté par l’emplacement MusicBrainz comme mise à jour explicite, testé avec une clé de test. Un composant `music-results` de remplacement bloque la migration ; un composant en pause ou retiré donne un module en pause ; l’accord réseau est demandé ; après un retrait, l’adaptateur intégré ne reprend pas.
  - **0.0.123 (#16, #17) :** les opérations de l’adaptateur intégré sont révoquées à la bascule, sans écriture tardive. Les références de pochettes enregistrées sont converties dans la transaction d’installation. Le composant `music-results` est signalé comme non utilisé après migration ; il n’est pas supprimé.
  - **0.0.124 :** paquets TMDB 0.9.0 et MusicBrainz 1.0.0 signés par le propriétaire, embarqués et proposés par le dépôt fourni, jamais installés automatiquement. Migration, choix, accords, redémarrage et restauration testés avec les vrais paquets et la seule clé officielle. Instance isolée de recette : `scripts/run-recette.mjs`.
  - **0.0.125 (#19) :** l’aperçu annonce l’état que donnera l’installation (`activeAfterInstall`, règle de l’installation relue sans écriture) et l’accord demandé, même sans version précédente, dans le dépôt comme à l’import. Présentation commune et générique.
  - **À faire :** recette dans l’interface avec le propriétaire. Ensuite, retrait du code propre à MusicBrainz, après vérification des dépendances et avec un parcours de compatibilité pour les installations non migrées : la migration reste volontaire. Essai visuel par une instance de test isolée à prévoir (revue de la 0.0.114).

- **Lot 3 — accords réseau par source (préparation, 7 décembre 2026, base 0.0.130).**

  **Livré en 0.0.131 (3a, 3b, 3c), à valider par la revue :** accords par source sur l’adaptateur générique, migration (schéma 55), contrôle avant le réseau, contrat d’accès avec `sources`, cases par source, aperçu nommant les sources en attente. Écart avec la proposition ci-dessous : l’accord d’une source n’est pas lié à une empreinte exacte mais à l’ensemble de ses destinations. Une mise à jour qui en retire garde donc l’accord, réduit à celles qui restent, comme la règle précédente pour une restauration plus étroite. Détails dans [PROVIDERS](../extensions/PROVIDERS.md). Les adaptateurs approuvés (TMDB 0.8.x, MusicBrainz intégré) gardent leur accord unique.

  **Existant.**
  - L’accord est un interrupteur unique par module : service `metadata.http.v1`, opération `get` (`extension_authorizations`, une ligne par module). Il couvre toutes les destinations du paquet installé, affichées ensemble (`NetworkHosts`).
  - Une mise à jour qui ajoute ou change une destination retire l’accord entier (`networkWidened`, 0.0.106). Une réinstallation après retrait repart sans accord (0.0.107).
  - Les appels sont déjà faits source par source : `providerSourceCall` reçoit une source déclarée et n’autorise que ses destinations (adresse de base, puis redirections déclarées à chaque étape).
  - Le retrait de l’accord coupe les appels en cours du module (`accessDenied` et annulation sous le verrou du cycle de vie).
  - Les adaptateurs natifs approuvés (TMDB 0.8.x, MusicBrainz intégré) ont leurs propres services ; ils ne sont pas concernés tant qu’ils restent en service.

  **Proposition.**
  1. **Unité d’accord : la source déclarée** (`transport.Source.ID`). L’accord d’une source est lié à son empreinte : adresse de base, redirections et domaines de redirection, en forme canonique. Une source dont l’empreinte change n’est plus couverte.
  2. **Interrupteur général conservé.** `metadata.http.v1/get` reste l’accord du module ; l’accord par source s’y ajoute. Sans interrupteur, aucun appel.
  3. **Mise à jour.** Une source inchangée garde son accord ; une source nouvelle ou modifiée attend un accord. Aucun accord n’est élargi automatiquement, et une source retirée perd le sien.
  4. **Contrôle avant le réseau.** `providerSourceCall` refuse une source non couverte avant toute requête, cache compris, avec un message clair. Retirer l’accord d’une source annule les appels en cours du module, comme aujourd’hui.
  5. **Migration.** Un module qui a l’accord aujourd’hui reçoit l’accord de toutes les sources de son paquet installé, avec leurs empreintes actuelles. Sans accord, rien n’est accordé. Choix et révisions conservés.
  6. **Contrat HTTP.** Vue d’accès versionnée qui ajoute les sources (identifiant, libellé, destinations, état). Écriture par liste explicite de sources, champs inconnus refusés, contrôle de révision au moment de l’écriture.
  7. **Interface.** Une case par source sous l’accord du module, dans le formulaire existant (thèmes et protections de #21 conservés). L’aperçu d’installation nomme les sources qui demanderont un accord.

  **Découpage.**
  - **3a :** stockage, empreintes, migration et contrôle dans le transport générique ; tests serveur avec le paquet d’exemple et la source fictive.
  - **3b :** contrat HTTP et formulaire d’accès par source.
  - **3c :** aperçu d’installation et de mise à jour par source, dans le dépôt comme à l’import.

  **Décisions (propriétaire, 7 décembre 2026 : « Continue », sur les propositions ; revue GPT à venir).**
  - Accord partiel permis : un module fonctionne avec une partie de ses sources ; chaque appel à une source refusée échoue avant le réseau, et la carte signale les sources sans accord. La variante des sources « requises » n’est pas retenue.
  - Retrait de l’accord d’une seule source : tous les appels en cours du module sont annulés.

- **Lot 4 — connecteurs de téléchargement déclarés (préparation, 8 décembre 2026, base 0.0.133).**

  **Déjà déclaré par le composant de demandes.** Le composant `acquisition` (module WASI remplaçable de Films et Séries) fournit, connecteur par connecteur : opérations et chemins relatifs (`describe-transport`), formats JSON (`describe-wire`), programme d’envoi (`submission-workflow`), aperçu, suivi, association des imports et disponibilité. L’hôte garde l’adresse saisie par l’administrateur, la clé dans l’espace secret, l’en-tête d’authentification, les délais et tailles bornés, le refus des redirections ; le module ne fournit ni autorité, ni en-tête, ni paramètre libre.

  **Encore fixé par l’hôte :**

  | Où | Constat |
  |---|---|
  | `extension-kit/acquisitionconfig` | Liste `connectors` : `radarr` → Films, `sonarr` → Séries ; un seul connecteur par type ; propriétaires de réglages réservés dérivés de cette liste ; formulaire de connexion fixe (adresse, clé, profil, destination, bibliothèque). |
  | `capabilities/acquisition/v1` | Les validations (requête, transport, formats, programme, suivi, observations, aperçu) testent les noms `radarr` et `sonarr` au lieu d’un comportement déclaré. |
  | `server/acquisition_arr.go` | Espace d’identifiants demandé au fournisseur fixé par type (`tmdb` pour Films, `tvdb` pour Séries) ; contrôle d’identité du service par le champ `appName` égal au nom du connecteur ; en-tête `X-Api-Key`. |
  | Routes, formulaires, paquets | Parcourent la liste de l’hôte (`ConnectorFor`, `ConnectorKind`, `Connectors`), dans `acquisition*.go`, `extraction_packages.go`, `acquisition.ts`, `DownloadConnector.svelte`. |

  **Proposition.**
  1. **Déclaration versionnée** par le composant de demandes (`describe-connectors`) : identifiant (motif restreint), libellé, type servi, modèle de comportement (`film` ou `série`, les deux modèles que le contrat sait déjà valider), espace d’identifiants demandé au fournisseur, nom attendu dans la réponse d’état. Les validations du contrat portent sur le modèle déclaré, plus sur le nom.
  2. **L’hôte garde** l’adresse saisie, la clé secrète, l’en-tête d’authentification (liste fermée, `X-Api-Key` pour ce lot), délais, tailles, refus des redirections. Aucune capacité nouvelle n’est donnée au module.
  3. **Réglages** sous `mosaune.acquisition.<identifiant déclaré>`. Radarr et Sonarr gardent leurs propriétaires, réglages et clés. Un connecteur absent d’une nouvelle version est mis en pause, sans perte de réglages ; le retrait du dernier composant suit la règle actuelle (`Reconcile`).
  4. **Compatibilité.** Le composant fourni déclare `radarr` et `sonarr` à l’identique. Un ancien composant sans `describe-connectors` garde la liste historique, figée dans le code de compatibilité ; elle ne sert plus de source pour un nouveau connecteur.
  5. **Preuve.** Un composant de demandes d’exemple (vrai module WASM) déclare un connecteur fictif servi par un serveur de test local : réglages, aperçu, envoi, suivi et retrait, sans modifier `acquisitionconfig` ni nommer ce connecteur dans le serveur.

  **Découpage proposé.** 4a : déclaration, contrat par modèle et compatibilité, tests serveur. 4b : réglages, routes et formulaire génériques. 4c : composant d’exemple et preuve complète.

  **Décisions du propriétaire (8 décembre 2026).**
  - **Un connecteur actif par type.** Plusieurs connecteurs peuvent être déclarés ; l’administrateur choisit celui qui sert chaque type. Le choix de la destination à chaque demande est reporté.
  - **Déclaration par le composant de demandes**, remplaçable en bloc. Des paquets de connecteurs séparés et cumulables relèvent d’E4.
  - **Signature reconnue exigée** pour tout connecteur autre que ceux de la liste historique (Radarr, Sonarr) : le composant qui le déclare doit être signé par une clé de confiance (la clé officielle seule par défaut). Un composant importé sans signature garde les règles actuelles et ne peut déclarer que les connecteurs historiques.
  - **L’adresse saisie vaut accord réseau** : elle vient de l’administrateur, pas du paquet. L’enregistrer avec sa clé autorise les appels vers elle seule ; redirections toujours refusées, aucune case d’accord supplémentaire.

  Revue GPT (#3) : conception validée ; garder la compatibilité des anciens composants non signés avec Radarr et Sonarr ; prouver qu’un composant non signé ne peut ni ajouter un connecteur ni détourner un nom historique, et qu’un nouveau connecteur signé n’hérite ni de l’adresse ni de la clé d’un autre.

  **Avancement :**
  - **0.0.134 (4a) :** déclaration `describe-connectors` (`acquisition.plan.v1`), validations du contrat par modèle, noms historiques figés pour tout composant, signature optionnelle des composants exécutables (`signature.ed25519`, clés de confiance des paquets), contrôle à l’import, à la restauration et à l’installation par archive de famille, propriétaire de réglages par connecteur déclaré. Détails et tests dans le [CHANGELOG](../history/CHANGELOG.md).
  - Revue GPT de 4a (#3) : passer à 4b ; brancher écrans et routes sur les connecteurs déclarés par le composant actif, garder le choix explicite de l’administrateur avec au plus un connecteur actif par type, vérifier qu’un identifiant absent de la déclaration active ne permet ni de lire ni de modifier les réglages.
  - **0.0.135 (4b) :** déclaration lue à chaque session, signature revérifiée depuis l’archive installée ; liste de l’hôte retirée d’`acquisitionconfig` ; routes limitées aux connecteurs déclarés (404 sinon) ; connecteur d’un type = le seul déclaré activé par l’administrateur, seconde activation refusée, aucun remplacement implicite ; espace d’identifiants, nom de service et libellé lus dans la déclaration ; aperçu nommant un connecteur déclaré ; retrait effaçant aussi les réglages des connecteurs déclarés ; signature vérifiée par l’annulation d’archive de famille.
  - Revue GPT de 4b (#3) : validée ; #25 et #26 corrigées en 0.0.136 et clôturées.
  - **0.0.137 (4c) :** [composant d’exemple](../../extension-kit/examples/acquisition-connector/README.md) construit séparément, déclarant le connecteur Films `cinedemo` avec ses propres routes, noms JSON, formulaire et messages ; signé avec une clé de test, refusé sans signature. Parcours complet avec un service fictif local : formulaire, test de connexion, réglages, aperçu, envoi, suivi (téléchargement puis import) et retour au composant fourni (demande en pause, réglages conservés). Aucun changement du serveur (hors version) ni d’`acquisitionconfig`. Le parcours a révélé un défaut du contrat : les observations de suivi perdaient le modèle d’un connecteur déclaré, dont le suivi était refusé ; corrigé dans `acquisition/v1`.
  - **0.0.138 :** cœur minimal de l’exemple relevé à 0.0.137 (#27).
  - Revue GPT (9 décembre 2026) : lot 4 validé, #27 clôturée.

- **Lot 5 — limites de ressources des extensions (préparation, 9 décembre 2026, base 0.0.138).**

  **Limites déjà appliquées.** Chaque composant WASI tourne dans son propre moteur (`extension-kit/runtime`) :

  | Limite | Valeur par défaut | Écarts fixés par l’hôte |
  |---|---|---|
  | Mémoire linéaire par appel | 64 Mio (16 à 256 permis) | Informations musicales : 128 Mio |
  | Durée d’un appel | 2 s | Demandes : 8 s ; expérience de fiche : 10 s ; catalogues et résultats musicaux : 4 s ; informations musicales : 10 s ; fournisseurs : 15 s (3 s pour le test de démarrage) |
  | Compilation | 15 s | — |
  | Code, entrée, sortie, journal | 8 Mio, 64 Kio, 256 Kio, 8 Kio | Entrées et sorties élargies (jusqu’à 1 Mio, 12 Mio pour les informations musicales) selon le contrat |
  | Modules par moteur | 4 | 1 dans le serveur |
  | Appels simultanés par moteur | 1 (sinon « occupé ») | — |
  | Réseau (fournisseurs) | Délais, tailles, cadence et cache déclarés par source, bornés par le profil de transport | Cache commun de 16 Mio pour tous les fournisseurs |

  **Ce qui manquait.** Rien ne bornait ce que les extensions font **ensemble**. Les composants de demandes, fiches, catalogues et reconnaissance créent un moteur par opération ; les fournisseurs gardent le leur. Plusieurs pages ouvertes, une analyse et des fournisseurs lents pouvaient donc cumuler sans limite moteurs, appels et mémoire réservée. Un seul composant très sollicité pouvait aussi occuper toute la place. Le cache réseau commun peut être rempli par un seul fournisseur.

  **Découpage.**
  - **5a — budget commun d’exécution.** Un budget partagé par tous les moteurs du serveur borne : les moteurs vivants, les compilations et appels simultanés, la somme des plafonds de mémoire des appels en cours (chaque appel réserve tout son plafond, pas ce qu’il utilise), et la part d’un même module. Un travail sans place attend au plus une durée bornée, puis il est refusé explicitement (`ErrBudget`), jamais exécuté hors budget ni mis en file sans limite. L’attente s’arrête aussi avec l’appelant, la désactivation ou la fermeture du moteur. Valeurs **provisoires**, choisies pour ne pas gêner les usages actuels.
  - **5b — cache et outil de mesure.** Part maximale du cache réseau par fournisseur, à l’intérieur du plafond commun. Mode de mesure du laboratoire (`extension-kit/cmd/lab`) avec plusieurs extensions simultanées, pour relever mémoire du processus, temps de compilation et d’appel.
  - **5c — seuils définitifs.** Mesures sur ARM64 (Pi 5) avec l’outil de 5b, puis valeurs fixées et documentées. Le stockage par extension relève du lot 6, qui fixera son quota.

  **Avancement :**
  - **0.0.139 (5a) :** `runtime.Budget`, partagé par tous les moteurs du serveur (`server/extension_budget.go`). Valeurs provisoires : 32 moteurs vivants, 8 travaux simultanés, 768 Mio de plafonds cumulés, 4 travaux par module, attente maximale de 10 s. Un test vérifie qu’aucun moteur du serveur n’est créé hors de ce budget. Détails et tests dans le [CHANGELOG](../history/CHANGELOG.md).
  - **0.0.140 (revue de 5a, #28 et #29) :** un appel est lié à la génération de son module avant d’attendre, donc une désactivation l’annule même après une réactivation immédiate. Le démarrage d’un moteur attend au plus la durée de la requête ; le moteur démarré garde sa propre durée de vie. Une saturation est rapportée comme temporaire (503, `Retry-After`, « Réessayez ») et ne compte pas comme un échec dans la file d’identification ; les vrais défauts gardent le diagnostic du paquet.
  - **0.0.141 (#29) :** même réponse temporaire (503, `Retry-After`) à l’installation et à la restauration d’un paquet fournisseur, sans rien modifier ; les conflits de version restent en 409.
  - **0.0.142 (5b) :**
    - **Cache réseau.** Toutes les écritures passent par `storeProviderCache` (`server/provider_cache.go`). Elle applique le plafond global (16 Mio) et une part par fournisseur (provisoire : 4 Mio). Quand sa part est pleine, un fournisseur libère d’abord ses propres entrées les plus proches de l’expiration ; il ne touche jamais celles des autres ni les images conservées. Si l’entrée ne tient toujours pas, rien n’est écrit.
    - **Mesure.** `lab -parallel` fait tourner la démonstration et les trois modules de reconnaissance dans plusieurs moteurs simultanés, sous un budget commun. Il relève la mémoire du processus (résidente sous Linux, tas et mémoire réservée par Go), les temps de compilation, d’appel et d’exécution, et le pic du budget. Aucun seuil n’est fixé : c’est l’outil des mesures ARM64 du lot 5c.
  - **0.0.143 (revue de 5b, #30 et #31) :** une image et l’entrée de cache qui la désigne sont écrites dans la même transaction (`storeProviderImage`). Un refus de quota annule les deux : aucune image orpheline, et une image déjà partagée reste intacte. Le laboratoire se construit depuis une copie neuve avec `node scripts/build-lab.mjs`, jusqu’à l’exécutable Linux arm64 ; la CI le vérifie avant les autres étapes.

## Décisions du propriétaire (30 novembre 2026)

- **Confiance :** la clé officielle reste la seule clé reconnue par défaut. L’ajout de clés communautaires par l’administrateur sera conçu plus tard. Ajouter un dépôt GitHub ne donne jamais de confiance automatique.
- **MusicBrainz :** il doit passer par l’adaptateur générique (lot 2). Garder ses règles dans le noyau ne doit pas devenir une exception permanente.
- **Fournisseur de démonstration :** une source fictive locale suffit, mais avec un véritable paquet WASM installé par le parcours normal.
- **Connecteurs :** le lot 4 reste dans E3. D4 concerne les téléchargements d’autres médias, pas le découpage de Radarr/Sonarr.
- **Validation :** l’installateur seul (lot 1) ne prouve pas l’indépendance d’un second fournisseur. La preuve complète exige aussi l’adaptateur générique (lot 2), sans code propre à ce fournisseur dans le serveur.

## Hors E3

- Le raccordement des routes `/music/…` aux familles relève d’E4/E5 (voir [E2-AUDIT](E2-AUDIT.md)).
- La licence et la politique communautaire restent des décisions ouvertes (N4) : cet audit ne les tranche pas.
