# Roadmap active

Mise à jour : 10 décembre 2026, base 0.0.143 (adresses des écrans, hors lots E : [ADDRESSES](architecture/ADDRESSES.md)). Ce document remplace les anciennes listes dispersées. **Ordre : E → P → N**, puis élargissement progressif. Pas de dates promises sans estimation du lot. Les objectifs peuvent évoluer ; toute décision contraire à [DECISIONS](product/DECISIONS.md) doit être explicite.

Les capacités déjà livrées sont dans [STATUS](STATUS.md). Une case ne se coche qu’avec code, documentation et preuve adaptée ; un changement de dossiers ou un pourcentage ne suffit pas.

## E — Terminer les extensions regroupées (priorité actuelle)

- [x] **E1 — Configuration générique.** Remplacer les formulaires/guides spécifiques encore imposés par le serveur ou l’UI (notamment `MetadataSettings.svelte` et les adaptateurs de configuration). Vérifier secrets, permissions, migrations et erreurs avec un autre fournisseur. Fini quand il peut déclarer ses réglages sans modifier l’écran central.
  - [x] 0.0.86 : écran des fournisseurs de métadonnées rendu depuis le schéma déclaré ; ancienne route de clé soumise aux règles du fournisseur ; testé avec un second fournisseur.
  - [x] 0.0.89–90 : écrans Téléchargements sans nom de connecteur ; le serveur annonce le type de médias de chaque connecteur depuis une liste unique (`acquisitionconfig.Connectors`). La liste des connecteurs reste approuvée par l’hôte (ouverture à un connecteur tiers : E3).
  - [x] 0.0.91 : écrans des modules d’analyse (reconnaissance, catalogues, fiches, tags, demandes) rendus depuis la description de chaque emplacement servie par l’hôte (`server/extension_slots.go`), sans branche par type dans l’interface. La liste des emplacements reste définie par l’hôte.
  - [x] 0.0.92 : conservation des réglages d’un autre fournisseur entre versions prouvée au niveau des réglages (`registerProviderSettingsFor` : champ ajouté, champ retiré conservé et masqué, retypage refusé sans effacement, retour arrière, autre propriétaire intact) ; logo d’attribution déclaré par le fournisseur (`attributionLogo`, fichier local uniquement).
  - Clos avec la 0.0.92 (CI verte). E1 couvre les réglages ; l’installateur de paquets fournisseurs, encore propre à TMDB, relève d’E3 et sa preuve de bout en bout y est un critère obligatoire.
- [x] **E2 — Services médias restants.** Auditer profils, recherche/découverte, associations, playlists, commandes et orchestration. Déplacer les règles métier et garder seulement les primitives communes dans le noyau. Les contrats profils/association/images existent déjà ; éviter de recommencer ces extractions. Fini avec un remplacement réel, absence de repli caché et tests de retrait pendant une opération.
  - [x] Audit initial : [E2-AUDIT](architecture/E2-AUDIT.md). Classement des playlists corrigé (règle « fichiers musicaux uniquement » encore dans le noyau).
  - [x] 0.0.93 : association d’album musical rattachée au composant de catalogue musical choisi, refusée sans lui ; clé vide = fichier seul ; changement de composant, droits et révisions vérifiés avant écriture (`album_association_test.go`).
  - [x] 0.0.94 : droits relus dans la base au moment d’écrire ; données ayant servi au regroupement (métadonnées, fichiers visibles) revérifiées, toute différence annule l’association.
  - [x] 0.0.95–96 : rattachement des œuvres dans la découverte rendu identique pour tous les types (association manuelle prioritaire, sinon identification) ; actualisation des fiches selon le format déclaré par le fournisseur ; formulation propre à chaque famille.
  - [x] 0.0.97 : file de métadonnées pilotée par les types déclarés par les familles (`module.Queued`), sans type écrit dans ses requêtes ni ses routes ; fournisseur désactivé pendant une recherche = fichier laissé en attente.
  - [x] 0.0.98 : types acceptés par les playlists déclarés par les familles (`module.Playlists`) ; droits actuels relus à l’enregistrement.
  - [x] 0.0.99 : œuvres des profils regroupées selon les types déclarés par les familles ; relevé des listes encore figées dans l’audit.
  - [x] 0.0.100 : `videoKind` supprimé (demandes : connecteurs déclarés, règle des saisons laissée au composant ; affiches : `module.Posters`).
  - [x] 0.0.101 : les trois règles Séries (épisode → série, titre cherché, plusieurs épisodes) sont déclarées par le module de reconnaissance via le contrat versionné [`media.recognition.v2`](../extension-kit/capabilities/recognition/v2/README.md) ; `server/family_rules.go` supprimé. Un module v1 ne déclare rien : ses fichiers attendent une nouvelle analyse au lieu d’une règle implicite. Migration 53 des reconnaisseurs fournis intacts, décisions complétées par nom, conservées après enrichissement.
  - [x] 0.0.102 : l’association d’album respecte aussi ces décisions (chaque fichier du groupe, décision revérifiée à l’écriture) ; aucun lien manuel n’y échappe.
  - Clos avec la 0.0.102 (revue validée, CI verte) : tous les lots de l’audit sont livrés. Les services Musique n’ont plus de règle métier dans le noyau ; leur raccordement à la famille (routes `/music/…`) relève d’E4/E5. Voir le relevé de l’audit.
- [ ] **E3 — Distribution indépendante.** Achever les adaptateurs fournisseurs et connecteurs comme capacités distribuables, ou formaliser précisément les primitives hôtes nécessaires. Étendre confiance des éditeurs, autorisations, quotas/budgets globaux, stockage privé et migrations sans permettre le chargement natif arbitraire. Fini avec un paquet externe crédible utilisant son format/sa source sans modification du noyau.
  - [x] Audit préparatoire : [E3-AUDIT](architecture/E3-AUDIT.md) (existant, écarts, sept lots proposés, décisions du propriétaire à prendre).
  - [x] 0.0.103 (lot 1) : installateur générique des paquets fournisseurs (`provider_package_host.go`), clés de confiance explicites (officielle seule par défaut), TMDB branché dessus ; second fournisseur WASM signé installé, configuré, mis à jour, restauré et retiré sans toucher TMDB. Son adaptateur reste un code de test jusqu’au lot 2. 0.0.104 : état attendu revérifié dans la transaction d’écriture.
  - [x] 0.0.105 (lot 2a) : adaptateur générique `metadata.v1` ; un fournisseur inconnu du serveur est installé depuis son paquet WASM signé, puis cherché et identifié contre une source fictive locale, sans code propre à lui dans le serveur. 0.0.106 : identité des modules protégée, accord réseau retiré si une adresse change. 0.0.107 : accord retiré aussi à la réinstallation.
  - [ ] Lot 2b : TMDB sur l’adaptateur générique ([#3](https://github.com/car-lito/mosaune/issues/3)). Fait en 0.0.108 : contrats déclarés (découverte, rangées, personnes, affiches, identifiants, bandes-annonces), prouvés avec le paquet d’exemple. Fait en 0.0.110 : module TMDB porté, mêmes résultats que l’adaptateur actuel sous une identité d’essai. Fait en 0.0.111 : migration officielle contrôlée, testée avec une clé de test, et chaîne de fabrication vérifiée. Fait en 0.0.124 : paquet 0.9.0 signé officiellement, proposé dans le dépôt fourni, migration prouvée avec le vrai paquet. Reste : recette dans l’interface, retrait du Go propre à TMDB.
  - [ ] Lot 2c : MusicBrainz sur l’adaptateur générique. Audit, découpage et décisions du propriétaire dans [E3-AUDIT](architecture/E3-AUDIT.md). Fait : redirections déclarées par source (0.0.115), parcours d’images commun (0.0.116), contrats musicaux et fournisseur fictif (0.0.117). Puis portage et comparaison (0.0.119–121) et préparation de la migration officielle avec une clé de test (0.0.122), puis continuité des opérations et des pochettes (0.0.123), puis paquet 1.0.0 signé officiellement et proposé (0.0.124). Reste : essai dans l’interface ([recette isolée](development/RECETTE-FOURNISSEURS.md)), retrait du code propre à MusicBrainz.
  - [ ] Lot 3 : accords réseau par source déclarée ([E3-AUDIT](architecture/E3-AUDIT.md)). Fait en 0.0.131 : accords par source sur l’adaptateur générique (accord partiel permis, retrait d’une source = arrêt des appels du module), migration, formulaire et aperçus. 0.0.132 : formulaire cohérent avec le paquet installé (#24, validée). Reste : essai dans l’interface.
  - [x] Lot 4 : connecteurs de téléchargement déclarés par le composant de demandes. Préparation et décisions du propriétaire (8 décembre 2026) dans [E3-AUDIT](architecture/E3-AUDIT.md) : un connecteur actif par type, signature reconnue pour un nouveau connecteur, adresse saisie valant accord. Découpage : 4a déclaration et contrat par modèle, 4b réglages et formulaires génériques, 4c composant d’exemple et preuve. Fait en 0.0.134 (4a) : déclaration `describe-connectors`, contrat par modèle, signature optionnelle des composants, noms historiques protégés. Fait en 0.0.135 (4b) : écrans et routes sur la déclaration du composant actif, connecteur non déclaré ni lu ni modifié, un connecteur actif par type choisi par l’administrateur. Fait en 0.0.137 (4c) : composant d’exemple signé construit séparément ([cinedemo](../extension-kit/examples/acquisition-connector/README.md)), parcours complet avec un service fictif local, sans changement du serveur ni d’`acquisitionconfig` ; suivi des connecteurs déclarés corrigé dans le contrat ; en 0.0.138, cœur minimal de l’exemple relevé à 0.0.137 (#27). Validé par la revue GPT (9 décembre 2026).
  - [ ] Lot 5 : limites de ressources des extensions ([E3-AUDIT](architecture/E3-AUDIT.md)). Découpage : 5a budget commun d’exécution, 5b part de cache par fournisseur et outil de mesure, 5c seuils définitifs mesurés sur ARM64. Fait en 0.0.139 (5a) : budget partagé par tous les moteurs du serveur (moteurs vivants, travaux simultanés, mémoire réservée cumulée, part d’un module), attente bornée puis refus explicite ; valeurs provisoires. Corrections après revue en 0.0.140–141 (#28, #29) ; 5a validé le 10 décembre. Fait en 0.0.142 (5b) : part du cache réseau par fournisseur sous le plafond global (valeurs provisoires) et scénario `lab -parallel` qui mesure plusieurs extensions simultanées (mémoire du processus, compilation, appels). Corrections après revue en 0.0.143 : image et référence écrites ensemble (#30), laboratoire construit depuis une copie neuve avec `node scripts/build-lab.mjs` (#31). En attente de la revue GPT (#3, #30, #31). Reste 5c : mesures sur ARM64 et seuils définitifs.
  - [ ] Critère obligatoire (reporté d’E1) : installer un second fournisseur par paquet, enregistrer ses réglages, le mettre à jour puis restaurer sa version précédente, sans perte de clé ni modification des réglages d’un autre fournisseur. L’installateur actuel (`provider_packages`, ligne unique `tmdb`) doit devenir générique pour cela.
- [ ] **E4 — Familles complètes.** Contraintes de versions inter-familles, changements de composition, dépendances partagées, éléments remplaçables/cumulables, installation partielle et récupération après échec. Retrait = nettoyage privé sûr, pas suppression des données partagées d’une autre famille.
- [ ] **E5 — Contributions UI complètes.** Relier les contrats de pages, menus, recherche et formulaires aux familles complètes ; généraliser langues/traductions et compositions nécessaires. Documenter ce qui peut être étendu et fournir des exemples sans JavaScript communautaire arbitraire.
- [ ] **E6 — Recette de sortie.** Depuis un catalogue vide : noyau seul ; Musique seule ; Films seuls ; Séries seules ; combinaisons ; ajout, remplacement, mise à jour, désactivation, retrait, restauration et redémarrage. Vérifier absence d’appels après désactivation, isolation des comptes, données conservées, conflits et pannes. Répéter Windows/Linux amd64/ARM64 et publier un exemple complet de famille extérieure au noyau avec composant remplaçant et contribution cumulable.

**Passage aux lecteurs :** E1–E6 démontrés ou écarts explicitement acceptés et documentés par le propriétaire. Ne pas déclarer « 100 % extensions » sur la seule présence d’interfaces Go.

## P — Lecteurs vidéo et musique personnalisés

- [ ] **P1 — Contrats et choix des moteurs.** Session commune (file, état, progression, commandes), capacités de plateforme, sélection explicite d’un lecteur alternatif. Choisir des bases open source après vérification des licences/maintenance. Un lecteur vidéo partagé Films/Séries ; lecteur audio fourni par Musique.
- [ ] **P2 — Vidéo.** Bandeau inférieur avec aperçu pendant navigation ; vue agrandie et plein écran ; lecture/pause, recherche temporelle, sauts, volume, pistes audio, sous-titres, erreurs utiles, clavier/télécommande. Thèmes appliqués partout.
- [ ] **P3 — Musique.** Bandeau permanent, pochettes, file/aléatoire/répétition, volume, progression ; clic pochette vers vue immersive, crédits et emplacements extensibles. Reprise sans interruption ni duplication de session.
- [ ] **P4 — Compatibilité mesurée.** Examiner fichiers/pistes ; lecture directe d’abord, remux/transcodage seulement si nécessaire et soutenable. Tester codecs, conteneurs, sous-titres forcés, synchronisation et changements de piste. Mesurer ressources sur petite machine. Ne pas confondre contrôles personnalisés et capacité de décodage.
- [ ] **P5 — Qualité progressive.** Lecture enchaînée, chapitres, détection/saut d’intro et générique, options audio avancées (gapless, normalisation, fondus selon faisabilité). Définir un socle P2/P3 acceptable avant d’attendre la totalité des raffinements.

Spécification détaillée : [PLAYERS](product/PLAYERS.md). Android peut partager les contrats sans partager le moteur du navigateur.

## N — Première installation NAS neuve et bêta

- [ ] **N1 — Parcours d’installation.** Import GitHub/CasaOS, volumes médias en lecture seule, données persistantes, HTTPS/certificats et premier admin ; guide novice complet. CasaOS 0.4.15 fait partie des cibles historiques à vérifier, pas une garantie universelle.
- [ ] **N2 — Recette matérielle.** Pi 5 ARM64, bibliothèque de plus de 1 000 films, reprise du scan après coupure, NAS indisponible, consommation au repos/en scan/en lecture. Définir puis publier budgets et limites observés.
- [ ] **N3 — Exploitation.** Sauvegarde/restauration, mise à jour d’image, retour arrière, compatibilité base/paquets, permissions des volumes, redémarrage et arrêt propre. Une rétrogradation de binaire ne doit pas être présentée comme un rollback sûr de base sans preuve.
- [ ] **N4 — Bêta communautaire.** Choisir licence, politique de contribution et de sécurité, canaux de retours, versions/releases, tests de démarrage vierge. Revue de confidentialité de chaque publication. Aucun déploiement personnel automatique.

## D — Découverte, suivi et demandes

- [ ] **D1 — Goûts et recommandations.** Favoris/historique comme signaux, suggestions inter-contenus, explication/source, préférences de langue/région et confidentialité. Ne pas présenter les seules sélections TMDB comme un moteur personnel complet.
- [ ] **D2 — Suivre des créateurs.** Chanteurs, acteurs, auteurs : nouveaux projets, sorties prévues, règles de demande automatique configurables, dédoublonnage et quotas.
- [ ] **D3 — Notifications.** Disponibilité réelle après import, erreurs de demandes et nouveaux projets ; préférences par compte, canaux extensibles, pas de bruit permanent.
- [ ] **D4 — Acquisition au-delà de la vidéo.** Gestionnaires compatibles musique/livres/autres, demande de pistes ou albums absents, contrats déclaratifs et permissions. Ne pas ajouter un téléchargeur torrent au noyau.

## C — Clients et mobilité

- [ ] **C1 — Android mobile.** Connexion, navigation et lecture ; téléchargements depuis le serveur, gestion du stockage hors ligne, expiration/droits, synchronisation des progressions et erreurs réseau.
- [ ] **C2 — Android TV.** Navigation au focus/télécommande, connexion et profils Mosaune ; priorité aux essais Chromecast APK ; validation ensuite sur autres appareils.
- [ ] **C3 — Intégrations système TV.** Reprise depuis l’accueil Android TV/Google TV ; examiner les API de profils et l’éventuel lien aux comptes Google, avec consentement et repli par sélection manuelle. Pas d’accord Google supposé ni de synchronisation implicite entre frères/comptes.
- [ ] **C4 — iOS optionnel.** Décider effort, distribution, coûts et moteur avant engagement. Garder les contrats clients portables.

## M — Familles supplémentaires

- [ ] **M1 — Livres audio.** Chapitres, vitesse, signets, minuterie, reprise fiable, séries/auteurs, hors-ligne ; socle de qualité inspiré d’Audiobookshelf/Audible.
- [ ] **M2 — Podcasts.** Abonnements/flux, nouveaux épisodes, téléchargement, reprise et rétention configurable.
- [ ] **M3 — Ebooks.** Formats retenus, lecteur adapté, progression, couvertures/auteurs, accessibilité et synchronisation.
- [ ] **M4 — YouTube.** Recherche/abonnements/lecture et intégration TV ; étudier base existante, maintenance et possibilité d’une expérience sans publicité. Compatibilité et conditions à vérifier avant choix ; pas de promesse universelle.

## Travaux transversaux permanents

- [ ] Internationalisation effective, traductions comme contributions, cohérence langue des métadonnées/bandes-annonces.
- [ ] Accessibilité clavier/tactile/TV, contraste des thèmes, tailles d’écran et absence de dépendance au survol.
- [ ] Mesures de performance, caches bornés, indexation incrémentale et absence de processus inutiles au repos.
- [ ] Sécurité : isolation des extensions, réseau/SSRF, secrets, sessions, permissions sur toute route, fichiers malformés et maintenance des dépendances.
- [ ] Documentation des contrats, compatibilité et dépréciations ; conserver un exemple contributeur exécutable.

## Entretien du dépôt

- [x] Dossiers serveur/ressources/documentation et guides historiques séparés (0.0.85).
- [x] Dossier de reprise public, décisions consolidées et roadmap globale (0.0.85).
- [x] Passe de confidentialité des fichiers suivis, archives de paquets et objets historiques accessibles (voir [périmètre](security/PRIVACY.md)).
- [ ] Choix final de licence et politique de confiance communautaire : décisions encore ouvertes, ne pas les deviner.
