## 0.0.143 — images refusées par le quota et laboratoire reproductible (#30, #31)

Refs #30, Refs #31, Refs #3. Revue GPT du lot 5b : deux défauts, à corriger avant les mesures sur le Pi.
- **Images refusées par le quota (#30).** L’image et la référence qui la désigne étaient écrites séparément : quand la part du fournisseur refusait la référence, l’image restait dans le stockage commun sans rien qui l’utilise, et chaque refus en ajoutait une.
  - **Une seule transaction.** `storeProviderImage` (`server/provider_cache.go`) écrit l’image et son entrée de cache ensemble. Si l’entrée est refusée (part ou plafond), tout est annulé : aucune nouvelle image ne reste. Une image déjà présente (même contenu, partagée avec une fiche, une playlist ou un autre fournisseur) n’est jamais modifiée ni supprimée.
  - **Portraits crédités (`pinVisual`).** Image et crédit sont conservés ensemble ou pas du tout ; un refus échoue comme avant, sans trace.
  - **Images des fiches (`visualImage`).** En cas de refus, l’image est affichée cette fois sans être conservée, et aucune entrée négative n’est écrite pour une image valide. Une image absente ou inutilisable garde son entrée négative de 10 minutes.
  - **Tests** (`TestRefusedImageLeavesNoOrphan`) : part occupée par une entrée conservée ; cinq portraits distincts puis une image déjà partagée refusés sans changer le stockage commun ; même contrôle pour `visualImage`, image tout de même affichée ; après libération de la part, image et référence conservées ensemble, image partagée réutilisée sans copie, images conservées servies sans nouvelle requête. Le test échoue sans la correction.
- **Laboratoire reproductible (#31).** L’ancien `extension-kit/scripts/build-lab.ps1` ne compilait que trois programmes WASI ; depuis une copie neuve, le laboratoire ne compilait pas, faute des modules officiels qu’il embarque.
  - **Nouveau script** `node scripts/build-lab.mjs`, à la racine, sans `npm ci` : il compile les modules déclarés dans `modules/bundled.go` (même liste que le serveur), le fournisseur TMDB et la démonstration, puis le laboratoire Windows amd64, Linux amd64 et Linux arm64 sans CGO dans `build/`, et lance un court essai `-parallel` sur la machine courante. L’ancien script est retiré ; les tests du kit passent par `node scripts/project.mjs check`.
  - **Vérifié** sur une copie des seuls fichiers suivis (sans aucun `.wasm`) sous Windows : les trois exécutables sont produits, celui pour Linux arm64 est bien un ELF AArch64, et l’essai parallèle réussit.
  - **CI :** le script s’exécute en premier sur Windows et Linux, donc depuis la copie neuve du runner ; l’exécutable Linux arm64 du laboratoire rejoint les artefacts de test pour le lot 5c.
  - Guides mis à jour : [construction](../development/BUILD.md) et [kit d’extensions](../../extension-kit/README.md).

## 0.0.142 — part du cache par fournisseur et mesure en parallèle (E3 lot 5b)

Refs #3. Revue GPT : lot 5a validé, #29 clôturée. Lot 5b : part du cache réseau par fournisseur, et scénario de mesure avec plusieurs extensions simultanées ; seuils définitifs réservés aux mesures ARM64 (5c).
- **Cache réseau (`server/provider_cache.go`).** Les trois écritures du cache (réponses HTTP, références d’images, images conservées et leurs crédits) passent par `storeProviderCache`, dans une transaction.
  - **Limites provisoires :** 16 Mio pour tous les fournisseurs (inchangé) et 4 Mio par fournisseur.
  - **Part pleine :** le fournisseur libère d’abord ses propres entrées les plus proches de l’expiration. Les entrées des autres fournisseurs et les images conservées au-delà de l’expiration ne sont jamais supprimées ici ; ces images comptent pourtant dans les limites.
  - **Si l’entrée ne tient pas** (plus grande que la part, part occupée par des images conservées, plafond global atteint), rien n’est écrit ni supprimé. Une conservation d’image échoue alors comme avant.
  - Réécrire une clé ne la compte plus deux fois.
- **Laboratoire (`extension-kit/cmd/lab -parallel`).**
  - La démonstration et les trois modules officiels de reconnaissance tournent ensemble, chacun dans plusieurs moteurs, sous un budget commun aux valeurs provisoires du serveur.
  - **Relevés :** par extension, temps de compilation, d’appel (attente comprise) et d’exécution (médiane, p95, max), refus et échecs ; pic du budget ; mémoire du processus (résidente et pic sous Linux, tas et mémoire réservée par Go partout).
  - Sortie lisible ou `-json`. Aucun seuil n’est fixé.
- **Tests.**
  - Cache : éviction limitée au fournisseur concerné et aux entrées les plus anciennes ; autre fournisseur intact ; réécriture d’une clé ; entrée trop grande ; images conservées comptées mais jamais supprimées, refus sans modification ; plafond global ; entrées expirées supprimées ; aucune écriture du cache hors de `storeProviderCache` (contrôle du code).
  - Laboratoire : scénario parallèle complet (4 extensions × 2 moteurs, budget réduit, aucun refus ni échec, comptes et pic du budget cohérents, mémoire relevée, résidente lue sous Linux) ; bornes des options ; calcul des médianes et p95.
- **Exemple local (Windows amd64, 20 processeurs, 2 moteurs × 10 appels)** : compilation ~2 s pour la démonstration, ~0,23 s par module de reconnaissance ; appels médians de 19 à 79 ms ; tas Go au pic ~1,4 Gio. Ce n’est pas une mesure de référence : le lot 5c mesure sur le Pi.

## 0.0.141 — budget plein pendant l’installation ou la restauration (#29)

Refs #29, Refs #3. Revue GPT : #28 validée et clôturée. Pour #29, l’installation et la restauration d’un paquet fournisseur répondaient encore `409` quand le budget commun était plein, comme pour un conflit de version.
- **Réponse.** Une saturation pendant l’installation ou la restauration répond maintenant `503` avec `Retry-After` et « Réessayez dans quelques instants ; aucun paquet n’est en cause ». Rien n’est modifié : le paquet installé reste le même. Les vrais conflits de version gardent `409` (et une version précédente altérée, `400`). Un seul aiguillage (`extensionProblem`) sert aux recherches et aux changements de paquet.
- **Tests HTTP** (`TestPackageChangesReportAFullBudget`), fournisseur générique signé, budget d’un seul moteur déjà occupé :
  - installation d’une mise à jour : `503`, `Retry-After`, « Réessayez », paquet inchangé et aucune réservation gardée ; conflit de version toujours `409` ; même requête réussie (`201`) dès qu’une place se libère ;
  - restauration : mêmes contrôles, puis `204` et version précédente rétablie après libération.

## 0.0.140 — budget : désactivation et démarrage des fournisseurs (#28, #29)

Refs #28, Refs #29, Refs #3. Revue GPT du lot 5a : deux défauts, à corriger avant le lot 5b.
- **Désactivation d’un appel en attente (#28).** Un appel est désormais lié à la génération du module **avant** d’attendre le budget commun. Une désactivation ou un retrait interrompt aussitôt l’attente et rend les réservations. Un ancien appel reste annulé même si le module est réactivé juste après ; un nouvel appel réussit dès qu’une place se libère. La fermeture du moteur garde ses garanties.
- **Démarrage d’un fournisseur (#29).**
  - L’attente d’un moteur suit maintenant le délai de la requête (`runtime.NewWithLifetime`). Un moteur déjà démarré garde sa durée de vie propre et survit à la requête qui l’a lancé.
  - La cause d’une annulation est conservée. Une saturation du budget devient un message temporaire (« Réessayez dans quelques instants ; aucun paquet n’est en cause »), en HTTP 503 avec `Retry-After` sur les parcours fournisseur. Les vrais défauts de démarrage gardent le diagnostic du paquet (502).
  - Le test de démarrage garde sa limite de 3 s, mais celle-ci ne commence qu’une fois l’appel admis (`runtime.WithRunTimeout`) : une attente de place n’est plus prise pour un module lent.
  - Mêmes règles pour le module TMDB (démarrage, recherche, fiche, catalogue).
  - Dans la file d’identification, une saturation ne compte pas comme un échec du titre : la file réessaie après une courte pause.
- **Tests.**
  - Moteur : désactivation puis réactivation pendant l’attente, retrait pendant l’attente, nouvel appel qui réussit après libération ; admission arrêtée par la requête, moteur toujours utilisable après la fin de celle-ci.
  - Serveur : fournisseur générique installé depuis un paquet signé, avec un budget d’un seul moteur déjà occupé. Une requête de 10 ms rend son délai sans attendre le budget. La saturation répond 503, `Retry-After` et « Réessayez », sans mettre le paquet en cause. La même recherche réussit dès que la place est libérée. Un vrai défaut garde le message du paquet.

## 0.0.139 — budget commun des extensions (E3 lot 5a)

Refs #3. Revue GPT : lot 4 validé, #27 clôturée ; passer au lot 5 en partant des limites existantes, couvrir plusieurs extensions simultanées et garder les seuils définitifs pour les mesures sur ARM64.
- **Limites existantes relevées** dans [E3-AUDIT](../architecture/E3-AUDIT.md) : mémoire, durée, tailles, compilation et un appel à la fois, **par moteur**. Rien ne bornait les extensions ensemble.
- **Budget commun** (`extension-kit/runtime/budget.go`), partagé par tous les moteurs du serveur (`server/extension_budget.go`) :
  - moteurs vivants ;
  - compilations et appels simultanés ;
  - somme des plafonds de mémoire des travaux en cours (chaque travail réserve tout son plafond) ;
  - travaux simultanés d’un même module, pour laisser de la place aux autres extensions.
- **Sans place**, le travail attend au plus une durée bornée, puis il est refusé (`ErrBudget`, distinct de « moteur occupé »). Il n’est jamais exécuté hors budget. Un travail plus grand que le budget entier est refusé tout de suite. L’attente s’arrête aussi avec l’appelant ou la fermeture du moteur. Les réservations sont rendues dans tous les cas, et une seconde fermeture du moteur ne rend rien deux fois.
- **Valeurs provisoires** : 32 moteurs, 8 travaux, 768 Mio, 4 travaux par module, 10 s d’attente. Elles ne servent qu’à ne pas gêner les usages actuels ; les seuils définitifs viendront des mesures sur ARM64 (5c).
- **Tests.**
  - Moteur : deux extensions simultanées dans le budget ; budget plein refusé après l’attente bornée ; travail en attente démarré dès qu’une place se libère ; part d’un module plafonnée sans priver une autre extension ; mémoire cumulée ; moteurs vivants et double fermeture ; attente arrêtée par l’appelant ou la fermeture ; validation des limites.
  - Serveur : aucun moteur créé hors du budget commun (contrôle du code) ; reconnaissance et composant de demandes en parallèle, réservations rendues.
- **Reste du lot 5** : part du cache réseau par fournisseur et outil de mesure (5b), puis seuils mesurés sur ARM64 (5c).

## 0.0.138 — cœur minimal de l’exemple cinedemo (#27)

Refs #27, Refs #3. Revue GPT : parcours de `cinedemo` validé sur 0.0.137, mais le manifeste annonçait un cœur minimal 0.0.135. Or le suivi d’un connecteur déclaré n’est accepté qu’à partir de 0.0.137.
- **Exemple** : `minCore` passe à `0.0.137` dans `extension.json` et dans le README de l’exemple. Un cœur 0.0.135 ou 0.0.136 refuse désormais le paquet à l’import au lieu d’accepter un connecteur dont le suivi échouerait.
- **Tests** (`acquisition_example_test.go`) : le manifeste et le README annoncent 0.0.137 ; le paquet signé est refusé par la validation d’un cœur 0.0.136 et accepté par celle d’un cœur 0.0.137 (même fonction que l’import serveur). Le parcours complet a passé avec le serveur en 0.0.137, puis en 0.0.138.
- Aucun changement du code serveur hors constante de version.

## 0.0.137 — composant d’exemple signé et parcours complet (E3 lot 4c)

Refs #3. Revue GPT de 4b : validée ; passer à 4c avec un composant d’exemple signé construit séparément et un service local fictif, sans changement du serveur ni d’`acquisitionconfig`.
- **Composant d’exemple** ([`extension-kit/examples/acquisition-connector`](../../extension-kit/examples/acquisition-connector/README.md)). Il remplace en bloc le composant fourni et déclare un seul connecteur Films, `cinedemo`. Routes, noms JSON, formulaire, plan d’envoi et messages de suivi lui sont propres et diffèrent de ceux de Radarr. Il est compilé à part par `node scripts/project.mjs check` (non suivi par Git) et n’est pas installable sur un serveur réel : seule la clé officielle y est reconnue.
- **Défaut corrigé dans le contrat `acquisition/v1`.** `ObservationPlan.Begin` ne recopiait pas le modèle du connecteur dans les observations de suivi. Le suivi d’un connecteur déclaré était donc refusé comme invalide (« invalid tracking observations »), y compris en 0.0.135–136, dont les tests s’arrêtaient à l’envoi.
- **Aucun changement du serveur** hors constante de version, **ni d’`acquisitionconfig`**.
- **Tests.**
  - Serveur (`acquisition_example_test.go`), Radarr restant configuré :
    - paquet construit séparément, refusé sans signature, puis signé avec une clé de test, installé et choisi ;
    - formulaire et libellé déclarés ;
    - mauvaise clé refusée sans la renvoyer, test de connexion, réglages enregistrés sans écriture vers le service ;
    - aperçu (qualité et dossier du service), confirmation et envoi dans le dialecte du service, sans aucun nom Radarr ;
    - suivi : téléchargement avec progression, puis import par le service ;
    - retour au composant fourni : demande en pause, service plus contacté, réglages conservés ;
    - Radarr jamais contacté ni modifié ; le nom `cinedemo` absent du code serveur et d’`acquisitionconfig`.
  - Contrat : observations d’un connecteur déclaré avec leur modèle, refus sans modèle.
  - Composant : déclaration, formulaire, transport et formats, refus d’un connecteur non déclaré, plan et suivi d’un film, réponses aux contrôles d’installation.
  - Contre-épreuve : sans la correction du contrat, le test du parcours échoue au suivi.
- **Limites.** Seul le modèle Films est démontré (le modèle Séries reste prouvé par Sonarr). L’état « disponible » dépend des fichiers locaux et n’est pas rejoué ici. L’en-tête d’authentification reste `X-Api-Key`.

## 0.0.136 — destination autorisée et suivi sans composant (#25, #26)

Refs #25, #26, #3. Défauts relevés par la revue du lot 4b, corrigés avant le lot 4c.
- **#25 — droit vérifié sur la destination réellement utilisée.** La route commune à l’aperçu et à l’envoi prend le verrou des demandes avant de lire la destination ; les modifications de réglages et la pause prennent ce même verrou, et un changement de composant annule la session. La destination (connecteur actif et ses réglages) est lue une seule fois : cet instantané est autorisé (droit de demande sur sa bibliothèque, refus générique sinon), puis prévisualisé, confirmé et envoyé sans relecture. Aucun service n’est contacté et aucun détail de destination n’est renvoyé avant cette vérification.
- **#26 — suivi en pause quand le composant est désactivé.** Sans déclaration active (composant désactivé, absent ou refusé), le suivi met en pause les demandes à vérifier avant toute lecture des réglages du connecteur et tout appel au service ; la demande est conservée et son suivi reprend à la réactivation, sans nouvel envoi. Un cycle interrompu (annulation, délai) ne change rien ; un composant désactivé pendant un cycle met en pause la demande en cours de suivi, dans son état d’avant.
- **Tests** (`acquisition_issues_test.go`) :
  - #25 : compte autorisé sur un seul dossier, destination déplacée par l’administrateur vers un autre dossier : aperçu et envoi refusés (403 générique, sans nom ni chemin) sans appel au service ; un aperçu préparé sur l’instantané autorisé décrit ce dossier, jamais le nouveau, et sa confirmation ne permet pas d’envoyer vers le nouveau.
  - #26 : demande envoyée, cycle annulé sans effet, composant désactivé avec des réglages rendus illisibles : demande en pause, aucun appel au service ; composant réactivé : suivi repris, aucun second envoi, la même demande est renvoyée par la route.
  - Contre-épreuves : avec une relecture des réglages dans l’aperçu ou sans le contrôle de droit de la route, le test #25 échoue ; sur le code de 0.0.135, le test #26 échoue (demande non mise en pause).

## 0.0.135 — écrans et routes sur les connecteurs déclarés (E3 lot 4b)

Refs #3. Revue GPT de 4a (#3) : brancher écrans et routes sur la déclaration du composant actif, garder le choix explicite de l’administrateur avec au plus un connecteur actif par type, refuser la lecture et l’écriture des réglages d’un connecteur non déclaré.
- **Déclaration du composant actif.** Chaque session de demandes lit les connecteurs déclarés par le composant qu’elle exécute. La confiance et le cœur minimal viennent de l’archive installée, comparée au code exécuté : la signature est revérifiée à l’usage, pas seulement à l’installation. Le composant fourni est reconnu à son code ; un ancien code d’usine sans déclaration garde Radarr et Sonarr.
- **Plus de liste dans l’hôte.** `acquisitionconfig` ne fixe plus `radarr → films`, `sonarr → séries` (`Connectors`, `ConnectorKind`, `ConnectorFor` retirés). Type servi, libellé, espace d’identifiants demandé au fournisseur et nom attendu du service viennent de la déclaration.
- **Routes.** La liste des réglages ne montre que les connecteurs déclarés. Test, enregistrement et pause d’un connecteur absent de la déclaration active répondent 404 avant toute lecture de ses réglages ; sans composant actif, rien n’est déclaré (pause comprise) : la liste est vide et l’écran l’indique. Sans connecteur actif pour un type, seul un administrateur en reçoit la raison ; un autre compte garde le refus de permission. Aperçu, envoi, suivi, transport et formats passent le modèle du connecteur déclaré ; l’aperçu nomme un connecteur non historique au composant (`PreviewQuery.connector`/`model`), qui doit le préparer sous ce nom.
- **Un connecteur actif par type, choisi par l’administrateur.** Le connecteur d’un type est le seul connecteur déclaré qu’il a activé. Activer un second connecteur du même type est refusé (409, « mettez d’abord en pause ») ; si un ancien choix déclaré de nouveau en laisse deux, aucun ne sert et l’hôte le signale, sans choisir à sa place. Un connecteur absent de la nouvelle déclaration n’est jamais remplacé par un autre : ses demandes passent en pause, ses réglages sont conservés.
- **Retrait.** Le retrait du dernier composant de demandes efface aussi les réglages des connecteurs déclarés (oubli de 4a), jamais ceux du composant lui-même.
- **Annulation d’archive de famille.** Elle vérifie maintenant la signature du composant restauré, comme l’import et la restauration.
- **Écran.** La carte d’un connecteur affiche le libellé déclaré ; l’envoi garde sa liste explicite de champs (le libellé n’est pas renvoyé).
- **Composant fourni 0.12.0.** Il prépare un connecteur déclaré que l’hôte lui nomme sous ce nom ; Radarr et Sonarr inchangés. L’installation vérifie l’aperçu connecteur par connecteur.
- **Tests.**
  - Serveur (`acquisition_active_test.go`) : composant signé déclarant un connecteur fictif et Sonarr ; liste limitée aux connecteurs déclarés, sans adresse ni clé de Radarr ; test, enregistrement et pause de `radarr`, d’un nom inconnu ou de `plan` refusés (404), réglages de Radarr inchangés ; aucun aperçu ni suivi vers Radarr, aucune requête vers son service ; connecteur déclaré configuré par les routes avec sa propre clé, service d’un autre nom refusé, demande complète envoyée à ce connecteur seul ; signature retirée des clés de confiance : composant refusé à l’usage ; retour au composant fourni : Radarr et son activation intacts. Deux connecteurs actifs pour un type : aperçu refusé sans appel réseau, seconde activation refusée, acceptée après la pause du premier. Retrait : réglages des connecteurs déclarés effacés, autres propriétaires conservés.
  - Contrat : aperçu nommant un connecteur déclaré, requêtes invalides refusées, requête historique inchangée. Composant : aperçu sous le nom demandé.
  - Écran (`download-settings.test.mjs`, Happy DOM) : libellé déclaré affiché, refus d’un second connecteur actif affiché, champs d’affichage non envoyés.
  - Contre-épreuves : sans le contrôle de déclaration des routes, sans la règle « un seul actif », sans le refus d’une seconde activation, sans la revérification de signature, sans la pause des demandes non déclarées ou sans le contrôle du nom de service, le test correspondant échoue ; de même pour l’écran sans le libellé déclaré.
- **Limites (4c).** Le parcours complet est prouvé avec une variante du composant fourni ; le composant d’exemple signé et son faux service, construits séparément, restent à faire. L’en-tête d’authentification reste `X-Api-Key`.

## 0.0.134 — connecteurs déclarés par le composant de demandes (E3 lot 4a)

Refs #3. Décisions du propriétaire du 8 décembre 2026 (conception validée dans #3).
- **Déclaration.** Le composant de demandes déclare ses connecteurs (`describe-connectors`, `acquisition.plan.v1`, cœur 0.0.134) : identifiant, libellé, type servi, modèle de comportement (`film` ou `series`), espace d’identifiants et nom du service. Le composant fourni (0.11.0) déclare Radarr et Sonarr à l’identique.
- **Contrat par modèle.** Requêtes, programme d’envoi, transport, formats JSON, suivi et observations sont vérifiés d’après le modèle, plus d’après les noms `radarr`/`sonarr`. Un connecteur déclaré transmet son modèle ; un connecteur historique jamais, si bien qu’une requête ne peut pas lui en donner un autre.
- **Noms historiques protégés.** Radarr et Sonarr gardent exactement leur déclaration pour tout composant, signé ou non : aucun composant ne peut reprendre ces noms pour un autre service ou un autre type.
- **Signature.** Un composant peut porter une signature de son éditeur (`signature.ed25519` sur le manifeste, qui lie le code par son empreinte). Seul un composant signé par une clé reconnue (la clé officielle par défaut) peut déclarer un connecteur hors de la liste historique ; à défaut, l’import est refusé sans rien modifier. Contrôlé à l’import, à la restauration et à l’installation par archive de famille.
- **Compatibilité.** Un composant écrit pour un cœur antérieur ne déclare rien et garde Radarr et Sonarr, signé ou non. Un composant pour 0.0.134 doit déclarer ses connecteurs.
- **Réglages.** Chaque connecteur a son propre propriétaire de réglages (`mosaune.acquisition.<identifiant>`), hors de l’API générique des modules ; un nouveau connecteur ne reprend jamais l’adresse ou la clé d’un autre.
- **Limites (lot 4b).** Écrans, routes, aperçu et envoi servent encore Radarr et Sonarr seuls ; le choix du connecteur actif par type, les formulaires et l’adresse comme accord réseau restent à faire. La restauration par annulation d’archive de famille vérifie encore le composant comme non signé.
- **Tests.**
  - Contrat : déclarations (noms historiques figés, bornes, doublons), modèle par requête, vérification par modèle du transport, des formats, du suivi et des observations. Format : signature vérifiée avec les seules clés de confiance, octets modifiés refusés.
  - Serveur (`acquisition_connectors_test.go`) : ancien composant non signé accepté avec Radarr et Sonarr ; composant non signé ou signé par une clé inconnue qui ajoute un connecteur refusé, registre inchangé ; reprise du nom Radarr pour un autre service refusée, signé ou non ; composant signé ajoutant un connecteur accepté, sans adresse ni clé héritée, réglages de Radarr intacts.
  - Contre-épreuve : sans le contrôle de signature, ou avec un contrôle des noms historiques limité à l’identifiant, le test correspondant échoue.

## 0.0.133 — tests de composants rendus (#21, #22)

Refs #21, #22, #3. Aucun changement de comportement de l’application.
- **Dépendance de développement.** `happy-dom` 21.0.4, version exacte, inscrite dans `package-lock.json` (accord du propriétaire). Elle sert uniquement aux tests ; l’interface livrée ne l’inclut pas.
- **Banc commun.** `web/src/render-harness.mjs` compile les vrais composants Svelte et modules TypeScript de `web/src` dans un dossier temporaire, avec le compilateur du dépôt, puis les affiche dans une fenêtre Happy DOM. Réponses synthétiques fournies par chaque test, attentes bornées, nettoyage du composant, de la fenêtre et du dossier. Aucun serveur, catalogue ni réseau.
- **#21** (`extension-configuration.test.mjs`, vrai `ExtensionConfiguration.svelte`) : réussite ou échec tardif de l’ancien propriétaire, échec d’un rechargement dépassé, nouvel état des accès après une installation ailleurs, choix d’accès non enregistrés conservés et signalés.
- **#22** (`app-navigation.test.mjs`, vrai `App.svelte` et vraie recherche) : une fiche encore en chargement ne remplace pas le résultat choisi ensuite.
- **Preuve.** Sans la correction de 0.0.130, deux cas #21 échouent ; le cas #22 échoue si l’on retire l’une ou l’autre de ses deux protections. Ces tests tournent dans `node scripts/project.mjs check`, donc dans la CI. Happy DOM ne prouve pas le comportement propre à un navigateur réel (Brave compris).

## 0.0.132 — formulaire d’accès et mises à jour (#24)

Refs #24, #3.
- **Avant.** Un formulaire d’accès lu pendant une mise à jour pouvait montrer les anciennes adresses avec la nouvelle révision ; l’enregistrer accordait une adresse jamais affichée. Un formulaire ouvert avant une désinstallation pouvait aussi s’appliquer au paquet réinstallé.
- **Lecture.** `GET …/authorizations` est servi sous le même verrou que les installations, restaurations et retraits : sources affichées et révision viennent du même paquet.
- **Écriture.** `PUT` vérifie dans sa transaction que les sources du formulaire sont exactement celles du paquet installé ; sinon 409, rien n’est modifié.
- **Réinstallation.** Une installation neuve sur l’adaptateur générique change toujours la révision des accords.
- **Tests.** `TestSourceConsentFormAcrossUpdate` : lecture avant mise à jour (la mise à jour attend, l’ancien formulaire reçoit 409), mise à jour avant lecture (nouvelles adresses affichées et accordables), accès résolu avant mise à jour (refus), restauration puis retrait et réinstallation (409). Trois de ces cas échouent sur 0.0.131 et passent sur 0.0.132. Pas d’essai dans l’interface.

## 0.0.131 — accords réseau par source (E3 lot 3)

Refs #3. Décisions du propriétaire : accord partiel permis ; retirer l’accord d’une source arrête tous les appels du module.
- **Avant.** Un module avait un seul accord réseau ; une mise à jour qui ajoutait une adresse le retirait entièrement.
- **Accord par source** (adaptateur générique). L’accord du module reste l’interrupteur général ; chaque source déclarée a son propre accord, pour les destinations qu’elle avait à ce moment. Une source sans accord n’est jamais contactée, avant le réseau comme avant le cache ; les autres fonctionnent.
- **Mises à jour.** Une source dont les destinations restent incluses garde son accord, réduit à celles-ci ; une source nouvelle ou élargie attend. L’aperçu nomme ces sources, la carte affiche « Source en attente d’accord ». Une réinstallation repart sans accord.
- **Formulaire et contrat.** Une case par source sous l’accord du module. `GET …/authorizations` ajoute `sources` ; `PUT` demande la liste exacte des sources accordées (obligatoire pour accorder, jamais implicite), sans champ inconnu et avec contrôle de révision.
- **Migration** (schéma 55). Un module qui avait l’accord reçoit celui de toutes les sources de son paquet installé ; aucun élargissement.
- Adaptateurs approuvés (TMDB 0.8.x, MusicBrainz intégré) inchangés.
- **Tests.**
  - Ciblés : `server/provider_source_consents_test.go` (accord partiel, refus avant le réseau, écritures refusées, annulation, mise à jour avec nouvelle source et révision, migration) et tests de redirections et de changement de source adaptés.
  - Web : `provider-management.test.mjs` (requête explicite, choix des sources, texte d’aperçu).
  - Pas d’essai navigateur ni de test de composant rendu.
  - CI de `d93a71e` en échec : deux tests (`TestGenericMusicProvider`, `TestGenericProviderFromPackage`) accordaient le module sans liste de sources, refusée depuis que cette liste est obligatoire. Les tests envoient désormais toutes les sources déclarées ; la règle du serveur est inchangée. Suite Go complète verte en local après correction.

## 0.0.130 — liens depuis un autre site, chargements périmés

Refs #21, #22, #3.
- **Liens depuis un autre site** (décision du propriétaire, revue GPT). Un lien suivi depuis une messagerie web ou un autre site ouvre la page Mosaune demandée. Exception limitée : `GET`, `Sec-Fetch-Mode: navigate`, `Sec-Fetch-Dest: document`, sur un chemin auquel l’application répond par sa page. API, flux médias, fichiers, `/healthz`, `fetch`, iframes, `HEAD` et écritures restent refusés ; contrôles d’hôte, de HTTPS et d’`Origin` inchangés. Détail dans [ADDRESSES](../architecture/ADDRESSES.md).
- **#21.** Une erreur d’un chargement de formulaire de fournisseur devenu périmé (autre propriétaire ou chargement plus récent) est ignorée comme l’était déjà sa réponse réussie. Une lecture réussie efface l’erreur d’un chargement précédent ; une erreur du chargement courant reste affichée.
- **#22.** Choisir un résultat de recherche, une personne ou une rubrique annule l’ouverture d’une adresse encore en cours : sa réponse tardive ne remplace plus le dernier choix.
- **Tests.**
  - Ciblés : `server/app_shell_test.go` (pages ouvertes depuis un autre site ; API, fichiers, iframe, `fetch`, écritures, hôte et origine refusés ; HTTPS direct), suite web (70) et `svelte-check`.
  - Composants rendus : banc de revue privé de GPT (vrais `App.svelte` et `ExtensionConfiguration.svelte` dans Happy DOM, réponses synthétiques différées), hors dépôt ; ses quatre cas, en échec sur 0.0.129, passent. Aucun test de composant rendu n’est encore dans le dépôt.
  - Pas d’essai navigateur pour cette version.

## 0.0.129 — une adresse pour chaque écran

Refs #3.
- **Avant.** L’adresse restait `/` partout : Retour quittait Mosaune et aucun lien ne rouvrait une fiche.
- **Adresses lisibles et versionnées** (contrat v1, [ADDRESSES](../architecture/ADDRESSES.md)) : `/films`, `/fiche/<id>`, `/oeuvre/<id>`, `/personne/tmdb/<id>`, `/reglages/metadonnees`, `/reglages/extensions/fournisseurs/tmdb`… Seuls des identifiants déjà exposés par l’API y figurent, jamais de chemin, clé ou nom de compte.
- **Historique.** Chaque navigation ajoute une entrée ; Retour/Avancer et la flèche ← la suivent. Les corrections automatiques remplacent l’entrée courante ; les filtres et recherches n’en créent pas.
- **Ouverture d’une adresse.** Rechargement, lien collé ou connexion préalable : le même écran s’affiche. Fiche absente : « Fiche introuvable ». Forme inconnue : « Adresse inconnue ». Rubrique ou extension non accessible : message clair. Jamais de page blanche.
- **Serveur.** `server/app_shell.go` sert l’application pour ces chemins, en HTTP local et en HTTPS direct ; les routes `/api/` et les fichiers statiques absents gardent leur réponse (401, 404).
- **Tests.**
  - Ciblés : `web/src/routes.test.mjs` (correspondance état ↔ adresse, adresses refusées), `server/app_shell_test.go`, ajout HTTPS dans `server/network_test.go`.
  - Navigateur (Chromium intégré, instance isolée, médias synthétiques) : retour à l’écran demandé après connexion ; Films → fiche → Retour ×2 → Avancer ×2 ; ouverture directe d’une fiche, de TMDB, d’une fiche et d’une adresse inconnues ; `/reglages` → `/reglages/compte`.
- **Limite.** Un lien ouvert depuis un autre site reste refusé par le contrôle d’origine existant (décision du propriétaire).

## 0.0.128 — suggestion d’alias e-mail de Brave sur la recherche (#20)

Refs #20, Refs #3.
- **Origine identifiée.** Les champs de clé des connecteurs de téléchargement (`type=password`, `autocomplete=new-password`) étaient hors de tout formulaire et présents, cachés, sur chaque page. Chromium regroupe les champs hors formulaire en un formulaire implicite. Une clé « nouveau mot de passe » le fait prendre pour une inscription. Le seul champ texte visible hors formulaire, la recherche, devient son « identifiant ». Brave ajoute alors « Nouvel alias d’adresse e-mail » à un tel champ, d’après `AddEmailAliasSuggestsion` dans brave-core : `autocomplete="off"` et `type="search"` n’y changent rien.
- **Preuve dans Brave**, avec des pages minimales locales :
  - recherche + clé cachée hors formulaire : bulle ;
  - recherche seule : rien ;
  - clé dans son propre formulaire : rien.
- **Correction.** L’adresse et la clé de chaque connecteur ont chacune leur propre formulaire, la clé seule dans le sien. La mise en page est inchangée (`display:contents`) et la touche Entrée n’envoie rien. Les attributs de recherche ajoutés en 0.0.126 restent.
- **Tests.**
  - Structure : `acquisition.test.mjs` vérifie que la clé est seule dans son formulaire.
  - Navigateur (Chromium intégré) : aucun champ de mot de passe hors formulaire sur la page, mise en page des connecteurs inchangée.
  - Brave, essai du propriétaire : plus de bulle, ni sur une page reproduisant la nouvelle structure, ni dans la recherche de Mosaune 0.0.128 (instance isolée). Un gestionnaire de mots de passe peut encore proposer d’en générer un dans le champ de clé, déclaré `new-password` pour ne jamais y remplir un mot de passe enregistré.

## 0.0.127 — formulaires des fournisseurs synchronisés après installation (E3)

Refs #21, Refs #3.
- **Défaut corrigé.** Après l’installation d’un paquet fournisseur (dépôt ou import), un formulaire déjà ouvert ailleurs (rubrique Métadonnées) gardait l’ancien accord, l’ancien schéma et leurs révisions. Le serveur refusait déjà l’enregistrement (400 ou 409) : aucun accès n’était rétabli.
- **Notification.** Les deux parcours d’installation préviennent maintenant les formulaires des fournisseurs, comme le faisaient déjà la restauration et le retrait.
- **Saisies préservées.** Un formulaire intact se recharge seul. S’il contient des modifications non enregistrées, il les garde et demande un rechargement. Les cases d’accès comptent désormais comme modifications. Un changement reçu pendant une opération du formulaire est traité à la fin de celle-ci, plus ignoré.
- **Chargement cohérent.** Réglages et accès sont lus puis affichés ensemble. Une réponse tardive, ou destinée à un autre fournisseur, est ignorée. Enregistrer les réglages garde les cases d’accès non enregistrées, et inversement. Après un refus, « Recharger les accès » relit l’état actuel.
- **Libellé.** Les paquets signés par la clé officielle affichent « Clé officielle Mosaune » au lieu de « Clé de développement Mosaune ». Clé et signatures inchangées.
- **Tests.**
  - Logique : `outsideSettingsChange` (notice propre ignorée, notice pendant une opération différée).
  - Navigateur, instance isolée, rubrique Métadonnées ouverte avant installation :
    - dépôt, formulaire intact : rechargé, accord décoché ;
    - import, case d’accès modifiée : choix gardé et avertissement ; enregistrement refusé (400) ; « Recharger les accès » affiche l’état réel ;
    - dépôt, langue modifiée : valeur gardée et avertissement.
  - Non essayés dans le navigateur : modification pendant le chargement, changement de propriétaire du formulaire.

## 0.0.126 — retours de la recette des fournisseurs (E3)

Refs #3. Constatés pendant la recette isolée de la 0.0.125 (étape 4).
- **Champs de recherche.** Le champ principal et celui de la découverte sont déclarés comme recherche (`type="search"`), sans remplissage automatique, avec les attributs d’exclusion des gestionnaires de mots de passe courants. Le bouton d’effacement natif est masqué au profit du bouton existant. **Non prouvé :** la suggestion « Nouvel alias d’adresse e-mail » de Brave apparaît toujours après ce changement ; son origine reste à identifier (#20).
- **Source surchargée.** MusicBrainz répondait `503` à toutes les recherches (« web server is currently busy », délestage de sa recherche), indépendamment de Mosaune. Le message générique devient « Source momentanément surchargée (HTTP 503). Réessayez dans quelques instants. » pour `429` et `503`, sans nom de fournisseur. Les autres codes gardent « Source indisponible ».

## 0.0.125 — aperçu des paquets fournisseurs : activation et accord (E3)

Refs #19, Refs #3.
- **Défaut corrigé.** L’aperçu du dépôt et celui de l’import annonçaient « installé désactivé » dès qu’aucune version précédente n’existait. C’était faux pour MusicBrainz 1.0.0, qui remplace l’adaptateur intégré et reste actif. Le nouvel accord réseau n’apparaissait pas dans le dépôt, ni à l’import sans version précédente. Le serveur, lui, bloquait bien le réseau sans accord.
- **Aperçu.** Le serveur annonce l’état après installation (`activeAfterInstall`), calculé par la règle de l’installation elle-même et relu sans écriture. Il ne change pas ce que fait l’installation.
- **Écrans.** Les deux écrans utilisent une même présentation générique, sans nom de fournisseur. Activation, version précédente et accord sont trois informations distinctes. L’accord demandé est toujours annoncé. La restauration n’est promise que s’il existe une version précédente.
- **Tests.** Quatre réponses réelles du serveur sont comparées à une même liste de cas, que le test web affiche : migration d’un adaptateur intégré active ou en pause, mise à jour TMDB, nouveau fournisseur. L’état obtenu après installation correspond à l’annonce.
- **Non inclus :** essai dans l’interface (recette avec le propriétaire).

## 0.0.124 — paquets officiels TMDB 0.9.0 et MusicBrainz 1.0.0 (E3, lots 2b et 2c)

Refs #3.
- **Paquets signés.** Le propriétaire a signé avec la clé officielle les deux paquets sur l’adaptateur générique. Ils sont embarqués dans `resources/packages` et proposés par le dépôt « Inclus avec Mosaune ».
- **Migration volontaire.** Rien ne les installe. Une installation neuve démarre toujours sur TMDB 0.8.0 et l’adaptateur MusicBrainz intégré ; une installation existante ne change pas au démarrage. L’administrateur les installe par l’aperçu et l’installation habituels de chaque emplacement.
- **Tests avec les vrais paquets** (clé officielle seule, sans clé de test) :
  - signature, identité, version et démarrage du module ; un octet modifié est refusé ;
  - fiches du dépôt et téléchargement identique à l’archive ;
  - aucun changement au démarrage, ni après redémarrage ;
  - migration des deux emplacements par les routes de l’interface : clé et langue TMDB conservées, choix `music-results` inchangé, accès réseau refusé avant accord, redémarrage, restauration de TMDB 0.8.0 ;
  - composant `music-results` en pause : MusicBrainz 1.0.0 s’installe en pause.
- **Recette isolée.** `scripts/run-recette.mjs` lance une instance vide dans `build/recette/<nom>/`, sur son propre port, sans ouvrir `data/`. Parcours : [RECETTE-FOURNISSEURS](../development/RECETTE-FOURNISSEURS.md).
- **Non inclus :** essai dans l’interface (à faire avec le propriétaire), retrait du code propre à TMDB et MusicBrainz.

## Après 0.0.123 — préparation de la signature MusicBrainz (sans nouvelle version du serveur)

Refs #3, Refs #17.
- **Script de fabrication.** `scripts/build-provider.ps1` accepte `-Provider musicbrainz` (TMDB reste la valeur par défaut) : il compile le module et produit `resources/packages/musicbrainz-<version>.mosaune.zip` avec l’outil vérifié. `-Version` est désormais obligatoire : l’ancienne valeur par défaut (0.5.0) était obsolète. La signature reste faite par le propriétaire, avec sa clé.
- **Test des pochettes.** Le cas sans cache demande la pochette du fournisseur (`?automatic=1`), sinon l’image choisie la masque. Le test vérifie aussi qu’une requête part bien vers la source.
- **Budget de la CI (Refs #18).** La suite serveur dépassait le délai global de 30 minutes sur le runner Windows, sans assertion en échec. Budget porté à 60 minutes, job à 90. Journal détaillé de chaque test et de sa durée conservé comme artefact, même après un échec. Aucun délai fonctionnel du produit n’est modifié.
- **Essai du script.** Compilation et refus sans la bonne clé vérifiés avec une clé d’essai jetable ; la clé publique officielle et les paquets publiés sont restés inchangés.

## 0.0.123 — continuité de la migration MusicBrainz (E3, lot 2c)

Corrections de la revue de la 0.0.122 (Refs #16, Refs #17, Refs #3).
- **Opérations de l’ancien adaptateur (#16).**
  - L’adaptateur MusicBrainz intégré inscrit désormais chaque opération dans le cycle de vie commun des fournisseurs.
  - L’installation du paquet garde ce cycle verrouillé pendant son écriture, puis annule toutes les opérations. Un résultat est donc enregistré avant la bascule, ou refusé.
  - Une requête réseau en cours est interrompue, une opération en attente est refusée. L’arrêt du serveur fait de même.
  - Le composant `music-results` n’est ni désactivé ni retiré pour cela.
- **Pochettes enregistrées (#17).**
  - Les références de pochettes des fiches MusicBrainz sont converties vers la forme du paquet (`visual:release/…`) dans la transaction d’installation, avec leur image en cache.
  - Seules les fiches MusicBrainz à référence valide sont touchées. Les autres fournisseurs et les images choisies restent intacts.
  - Une installation refusée ne convertit rien.
  - Inventaire : `works.artwork_ref` est la seule référence enregistrée. Les profils et portraits ne sont pas conservés, et les pistes n’ont pas d’image.
- **Composant music-results.** Après la migration, sa carte indique qu’il n’est plus utilisé par MusicBrainz. Il reste installé avec ses choix.
- **Tests.**
  - La reproduction de la revue est ajoutée telle quelle. Elle échoue sans les corrections et passe avec.
  - Les opérations révoquées couvrent : appel bloqué puis libéré, opération en attente, contexte d’écriture conservé, image en cours, adaptateur remplacé, nouvel adaptateur sans accord.
  - Les pochettes sont vérifiées avec et sans cache, après redémarrage, avec une image choisie, un autre fournisseur et une installation refusée.
  - Le signalement du composant est aussi testé.
- **Non inclus :** signature officielle, essai dans l’interface, retrait du code propre à MusicBrainz.

## 0.0.122 — préparation de la migration officielle de MusicBrainz (E3, lot 2c)

Troisième étape du lot 2c (Refs #3), préparée avec une clé officielle de test.
- **Fabrication.** `musicbrainz.Release` et l’option `-provider musicbrainz` de `cmd/package-provider` produisent le paquet signé (1.0.0 proposée), relu et démarré avant écriture. Le contrôle est partagé avec TMDB (`providers/official`). Le manifeste demande Mosaune 0.0.122.
- **Emplacement MusicBrainz.** L’adaptateur intégré accepte le paquet officiel d’identité exacte comme mise à jour explicite. Le fournisseur passe alors sur l’adaptateur générique, qui reste en place après un retrait ou un redémarrage.
- **Choix conservés.**
  - Composant `music-results` de remplacement : migration refusée, aussi au moment de l’écriture.
  - Composant en pause ou retiré : module en pause.
  - Accord réseau : jamais déduit ; l’aperçu l’annonce.
  - Retrait : plus aucune consultation. Réinstallation : en pause, sans accord.
- **Interface.** Le panneau du paquet indique un adaptateur intégré au lieu de « non installé ».
- **Documentation.** Deux caractères de contrôle retirés de PROVIDERS (« archive.org », « bbc.co.uk »).
- **Tests.** Migration, accord, redémarrage, retrait, réinstallation ; composant de remplacement, en pause ou retiré ; mode de secours ; paquets refusés (clé non officielle, identité d’essai, paquet TMDB, route des nouveaux fournisseurs) ; outil réel dans un dossier temporaire.
- **Non inclus :** signature officielle (propriétaire), essai dans l’interface, retrait du Go propre à MusicBrainz.
## 0.0.121 — suffixes publics refusés comme portée de redirection (E3, lot 2c)

Revue de la 0.0.120 (Refs #15, #3).
- **Contrat `transport`.** Un nom de `redirectDomains` qui est lui-même un suffixe public est refusé, même déclaré comme origine exacte : `co.uk`, `com.au`, `github.io`… La liste maintenue est la Public Suffix List, sections ICANN et privée, compilée dans `golang.org/x/net/publicsuffix` et disponible hors ligne. Ses jokers et exceptions s’appliquent. Les domaines ordinaires (`archive.org`, `bbc.co.uk`, `projet.github.io`) et les contrôles existants sont inchangés.
- **Dépendance.** `golang.org/x/net` v0.63.0 (pur Go, sans CGO). Elle fait monter `x/sys` en v0.50.0, `x/text` en v0.44.0 et `x/crypto` en v0.59.0. Le texte de licence est livré.
- **Tests** : reproduction de la revue (`TestReview120PublicSuffixScope`), jokers et exceptions, sous-domaines ordinaires.

## 0.0.120 — contrats complétés pour le paquet MusicBrainz (E3, lot 2c)

Décisions de #15 (Refs #15, #3). Détails : [PROVIDERS](../extensions/PROVIDERS.md).
- **Sous-domaines de redirection** déclarés par source (`redirectDomains`). Le nom doit déjà être une origine exacte de la source. Chaque saut est contrôlé, la portée `*.nom` est affichée et couverte par l’accord réseau, et l’élargir retire l’accord.
- **Configuration sans champ** (`fields: []`) : installation, formulaire « Aucun réglage », valeurs en sommeil conservées au fil des versions.
- **Présentation des éditions musicales** (`presentation/v1`) choisie par le module, vérifiée et recopiée partout. Le noyau ne tient aucune liste de types de sortie.
- **MusicBrainz** : le vrai manifeste (sans réglage, avec `*.archive.org`) s’installe sous une identité d’essai. La comparaison couvre aussi les pochettes redirigées et la présentation complète.
- **Parcours liste → fiche** : un élément de liste n’a ni pistes ni version de fiche ; l’ouvrir charge l’édition complète.
- `minCore` 0.0.120 pour ces trois ajouts.

## 0.0.119 — module MusicBrainz sur l’adaptateur générique, préparation (E3, lot 2c)

Étape 2 du lot 2c, voie A (Refs #3). L’adaptateur MusicBrainz actuel reste en service.
- **Module MusicBrainz** (`extension-kit/providers/musicbrainz/source`) bâti sur le code existant du composant `music-results`, et manifeste `musicbrainz.GenericManifest`.
- **Comparaison** avec l’adaptateur actuel sur une source fictive (`TestMusicBrainzPortMatchesHostAdapter`) : mêmes résultats et mêmes requêtes, sauf écarts voulus (référence d’image, portrait enregistré avec son crédit, rangée d’une seule page).
- **Adaptateur générique.** Un élément de liste musicale ne porte plus la version de fiche ; seule l’édition complète la porte.
- **Trois questions avant la migration** ([PROVIDERS](../extensions/PROVIDERS.md)) : hôtes de stockage d’archive.org, paquet sans réglage, type de sortie (Album, Single…).

## 0.0.118 — corrections de la revue des fournisseurs musicaux (E3, lot 2c)

Revue de la 0.0.117 (Refs #11, #12, #13, #14, #3).
- **#11.** Les capacités musicales annoncées viennent du paquet installé : `albumMatchModes` (`id` toujours, `title` avec `match`, `link` avec `link`) et l’identification d’artistes seulement si elle est déclarée. Les routes et le formulaire de correspondance suivent la même règle. Une recherche non offerte est refusée en 400 avant toute requête.
- **#12.** Le portrait crédité est résolu une seule fois avec son crédit, enregistré dans le stockage d’images commun, puis servi par une adresse liée à cette image précise, sans relancer le parcours.
- **#13.** Une rangée interprète son paramètre (artiste ou type) d’après sa déclaration dans le paquet appelé. `music` est un identifiant d’artiste valide.
- **#14.** Un parcours d’images interrompu par son délai répond toujours « Recherche d’image trop longue », même quand l’expiration survient au démarrage du moteur ou pendant la lecture des réglages. Auparavant, une erreur dérivée pouvait remplacer cette cause, par exemple un faux conseil de restaurer le paquet. C’est la cause de l’échec Windows de la CI 0.0.117. Sans interruption, l’erreur propre à l’étape reste inchangée. Une désactivation, un retrait d’accord ou un changement de paquet gardent leur propre cause.
- **Tests** : annonce HTTP et appels réels par sous-ensembles d’opérations, après mise à jour et restauration ; portrait avec source changeante, cache rempli, panne et interruption ; rangées par artiste et par type ; expiration avant toute requête, moteur froid et chaud, et pendant une requête bloquée. Interface : vérification Svelte et tests web.

## 0.0.117 — fournisseurs musicaux sur l’adaptateur générique (E3, lot 2c)

Troisième brique du portage de MusicBrainz, voie A (Refs #3).
- **Contrat `metadata.music-catalog.v1`.** Opérations `search`, `release` (édition avec pistes), `match`, `link`, `similar`, `shelf`, `profile` et `artists`, sans nom de fournisseur ni format d’identifiant imposé. Requêtes et résultats sont bornés et vérifiés l’un contre l’autre.
- **Adaptateur générique.** Un paquet qui sert le seul type `music` passe par les routes existantes de découverte, rangées, profils, correspondance d’albums et identification d’artistes. Chaque appel est vérifié contre les déclarations du paquet en service. Un portrait `visual:…` donne son crédit par le parcours d’images, en sept secondes au plus.
- **Fournisseur musical fictif** (`extension-kit/examples/music-provider`) : vrai module WASM, catalogue, pochettes avec miroir de redirection déclaré, portraits crédités, liens reconnus par le module.
- **Compatibilité.** `minCore` 0.0.117 est exigé. Un paquet vidéo ne peut pas déclarer d’opérations musicales, ni l’inverse. MusicBrainz est inchangé.
- **Tests** : contrat (`capabilities/musiccatalog`), règles de déclaration, et parcours complet par les routes avec le paquet fictif installé normalement (`TestGenericMusicProvider`, `TestGenericMusicDeclaration`).

## 0.0.116 — images en plusieurs étapes, capacité commune (E3, lot 2c)

Deuxième brique du portage de MusicBrainz, selon la décision du propriétaire du 4 décembre 2026 (Refs #3).
- **Contrat `metadata.visual.v1`.** Un paquet qui déclare `provider.visuals` résout ses images `visual:…` étape par étape. Le module choisit chaque requête d’après la réponse précédente : JSON sur une source déclarée, puis image sur une source d’images déclarée (chemin, ou adresse sous son adresse de base), ou « aucune image ». Il garde l’interprétation des réponses et les crédits (auteur, licence, page).
- **Contrôles de l’hôte, identiques pour tous les paquets :**
  - six étapes, 1 Mio de réponses JSON cumulées (l’image finale est bornée par sa source), vingt secondes au total ;
  - aucun octet d’image ni clé transmis au module, aucun service réseau pendant une étape ;
  - arrêt sans résultat à la désactivation, au retrait de l’accord ou au changement de paquet. Une réponse JSON déjà mise en cache par une étape terminée y reste.
- **Compatibilité.** `minCore` 0.0.116 et capacité déclarée sont exigés. Le moteur d’un paquet qui déclare le parcours accepte une entrée de 1 Mio, les autres gardent 64 Kio. Le composant MusicBrainz actuel est inchangé.
- **Tests** : contrat (`capabilities/visual`), règles de déclaration et parcours complet avec le paquet d’exemple contre une source fictive locale (`TestVisualWorkflow`, `TestVisualDeclaration`).

## 0.0.115 — redirections déclarées par source (E3, lot 2c)

Première brique du portage de MusicBrainz sur l’adaptateur générique, selon les décisions du propriétaire du 4 décembre 2026 (Refs #3).
- **Contrat de transport.** Une source peut déclarer `redirects` : les autres origines `https` vers lesquelles ses réponses peuvent rediriger (quatre au plus). Une source avec clé n’en déclare aucune ; aucun secret ne part vers une autre origine.
- **Contrôle à chaque étape.** La première requête vise l’adresse de base. Chaque redirection doit rejoindre l’adresse de base ou une origine déclarée par la même source, en `https`, en cinq étapes au plus. Dans l’adaptateur générique, une source sans déclaration ne suit plus aucune redirection.
- **Accord réseau.** Les destinations déclarées sont montrées à l’administrateur. Ajouter une destination, ou la déplacer vers une autre source, retire l’accord jusqu’à un nouvel accord.
- **Compatibilité.** Un paquet qui déclare des redirections exige `minCore` 0.0.115. Le profil `tmdb.v1` et le composant musical actuel gardent leurs origines fixes et refusent toute déclaration. MusicBrainz garde pour l’instant sa règle actuelle vers `archive.org`.
- **Tests** : contrat (`transport`), profil TMDB (`packageformat`) et parcours complet avec le paquet d’exemple contre une source fictive locale (`TestDeclaredRedirects`, `TestRedirectOriginsOnlyAsHops`, `TestRedirectWidening`).

## 0.0.114 — parcours administrateur après la migration de TMDB (E3, lot 2b)

Vérification du parcours administrateur après migration (Refs #3), par les routes qu’appellent la carte du fournisseur et ses réglages.
- **Carte du fournisseur.** Pour tout adaptateur qui l’indique, la gestion des fournisseurs donne maintenant l’état d’exécution : paquet installé, mode de secours, accès en ligne. L’interrupteur du module n’est proposé que là où il existe. Un TMDB migré, en attente du nouvel accord, affiche ainsi « Accès en ligne retiré » et non « Indisponible ». Cela vaut aussi pour les fournisseurs génériques.
- **Aperçu de mise à jour.** Quand la version demande un accès en ligne pas encore autorisé (`consentNeeded`), l’aperçu prévient que le fournisseur restera sans consultation jusqu’à l’accord, donné dans « Accès du module ».
- **Test du parcours** (`TestTMDBAdminJourneyAfterMigration`) : carte après migration (un seul interrupteur, accès retiré), réglages et clé conservés, nouvel accord, réglage appliqué à la consultation suivante, désactivation puis réactivation, absence de l’interrupteur de module, restauration depuis le panneau du paquet, puis accord de l’ancien service.
- **Interface :** vérification Svelte sans erreur, tests web réussis. Aucun essai dans le navigateur : il demande un paquet 0.9.0 signé par une clé officielle, donc la signature du propriétaire.

## 0.0.113 — commandes de paquet concurrentes à un changement d’adaptateur (E3, lot 2b)

Correction de la 0.0.112 demandée par la revue (Refs #10, Refs #3).
- **Problème.** Une installation de TMDB 0.9.1 commencée avant la migration vers 0.9.0 se terminait sur l’ancien adaptateur. Elle répondait 201 avec 0.9.1 enregistrée, alors que l’adaptateur en service gardait 0.9.0 en mémoire.
- **Routes.** L’installation, la restauration et le retrait d’un paquet lisent d’abord la demande, puis désignent le fournisseur sous le verrou des extensions. Ce verrou est gardé jusqu’à l’écriture et la recomposition. L’installation depuis un dépôt passe par la même route d’installation ; la route d’un nouveau fournisseur faisait déjà ainsi.
- **Adaptateurs remplacés.** Un adaptateur remplacé refuse installation, restauration et retrait (409). Le refus est synchronisé avec la fermeture : celle-ci attend la fin d’une commande en cours, qui est alors enregistrée avant que l’adaptateur suivant ne lise l’état.
- **Recomposition.** Elle vérifie aussi que l’adaptateur générique exécute exactement le paquet enregistré (empreinte), pas seulement le bon type d’adaptateur. Un emplacement vidé par un retrait revient à l’adaptateur TMDB, comme après un redémarrage.
- **Tests.**
  - La reproduction de la revue passe ; elle a été exécutée depuis un fichier temporaire.
  - Un nouveau test couvre l’installation pendant une migration (appliquée à l’adaptateur en service) et la restauration pendant une mise à jour (refusée, périmée).
  - Il couvre aussi le retrait, le redémarrage et la réinstallation de 0.8.0, puis un retrait pendant une migration (refusé, périmé).
  - Il vérifie enfin le refus par les adaptateurs remplacés et la concordance entre paquet enregistré et paquet chargé.

## 0.0.112 — commandes concurrentes à un changement d’adaptateur (E3, lot 2b)

Correction de la 0.0.111 demandée par la revue (Refs #9, Refs #3).
- **Problème.** Une pause commencée avant une migration de TMDB pouvait se terminer sur l’ancien adaptateur, déjà remplacé. Elle répondait « désactivé » alors que l’adaptateur en service restait actif.
- **Routes.** Les routes de l’état du fournisseur, de l’interrupteur du module et des accords réseau lisent d’abord la demande. Elles désignent ensuite le fournisseur sous le verrou que tiennent les installations, restaurations, retraits et recompositions. La commande s’applique donc à l’adaptateur en service.
- **Recomposition.** L’ancien adaptateur est arrêté avant que le nouveau ne charge l’état enregistré. Une écriture terminée avant l’arrêt est donc vue par le nouvel adaptateur.
- **Défense supplémentaire.** Un adaptateur remplacé refuse toute commande (409 : « adaptateur remplacé, rien n’a été modifié »). Le contrôle se fait dans la même section critique que l’écriture, et aussi quand il n’a plus de paquet.
- **Réglages du module.** Ils n’étaient pas concernés : une écriture préparée avant le changement est refusée, car l’empreinte du paquet est revérifiée dans la transaction.
- **Tests.**
  - La reproduction de la revue passe ; elle a été exécutée depuis un fichier temporaire.
  - Un nouveau test couvre les deux sens (migration et restauration) pour l’état, l’interrupteur du module et les accords. Il vérifie aussi le refus par un adaptateur remplacé, le refus d’un réglage périmé et la cohérence après redémarrage.

## 0.0.111 — migration officielle contrôlée de TMDB (E3, lot 2b, étape 3)

Troisième étape de la migration de TMDB (Refs #3), préparée avec une clé officielle de test.
- **Chaîne de fabrication.** L’outil `cmd/package-provider` construisait encore un manifeste `tmdb.v1` alors qu’il compilait la nouvelle source.
  - Il passe maintenant par `tmdb.Release` : manifeste générique, puis relecture signée et test de démarrage de l’archive produite, avant toute écriture.
  - Il refuse les anciennes options, une version antérieure à 0.9.0, un module d’une autre version ou identité, et l’écrasement d’une archive existante.
- **Format.** `ValidateOfficialGeneric` applique les règles génériques avec une identité officielle fixée. C’est le seul cas où un module `mosaune.*` passe ces règles.
- **Serveur.**
  - L’emplacement TMDB accepte les versions `tmdb.v1` et, avec une clé officielle, l’identité exacte et la propriété du module, les versions `metadata.v1`.
  - Après une installation, une restauration ou un retrait, et au démarrage, l’emplacement est servi par l’adaptateur qui correspond au paquet installé (`recomposeProvider`).
  - L’état du fournisseur enregistré par TMDB est respecté par l’adaptateur générique.
- **Accord réseau.** `metadata.http.v1` est plus large que `tmdb.api.v1` : l’ancien accord n’est jamais transféré. Le module attend un nouvel accord, annoncé par l’aperçu (`consentNeeded`). Il en va de même après une restauration.
- **Tests.**
  - Catalogue neuf et existant, migration, accord, révocation pendant un appel, redémarrage, restauration et version choisie.
  - Fournisseur désactivé, module en pause, accord refusé, paquet retiré.
  - Refus : signature, identité, route, propriété, test de démarrage, aperçu périmé.
  - Outil réel dans un dossier temporaire.
- **Non inclus :** signature officielle (propriétaire), essai dans l’interface, retrait du Go propre à TMDB. L’écran de pause propre à TMDB (`/metadata/tmdb-runtime`) ne s’applique pas à un TMDB migré, qui a un seul interrupteur. Non essayé dans le navigateur.

## 0.0.110 — module TMDB porté sur l’adaptateur générique (E3, lot 2b, étape 2)

Deuxième étape de la migration de TMDB (Refs #3).
- **Module.** Le programme TMDB (`extension-kit/providers/tmdb/source`, 0.9.0, non publié) ne passe plus par le service propre à TMDB (`tmdb.api.v1`). Il ne demande plus que `metadata.http.v1/get` sur la source déclarée `api`. Ses règles de recherche, de fiche et de catalogue sont inchangées.
- **Déclarations.** `tmdb.GenericManifest` décrit le module pour l’adaptateur générique. Deux déclarations sont ajoutées au format (`minCore` 0.0.110) :
  - `provider.detailVersion` : version des fiches, qui déclenche leur rafraîchissement ;
  - `provider.attributionLogo` : logo exigé par les conditions de TMDB, fichier servi par Mosaune.
- **Compatibilité.**
  - Les archives signées 0.4.0–0.8.0 ne sont pas modifiées et restent exécutées par l’adaptateur TMDB de l’hôte.
  - L’identité officielle reste refusée par le profil communautaire.
  - Aucune installation existante n’est migrée dans cette version.
- **Tests.**
  - Le module porté est installé sous une identité d’essai, avec une clé de test, puis exécuté par l’adaptateur générique.
  - Il donne les mêmes résultats et envoie les mêmes requêtes que le paquet 0.8.0 exécuté par l’ancien adaptateur. La comparaison couvre recherche, fiches, épisode, bandes-annonces, découverte, œuvres similaires, rangées, personne, affiches, identifiant TVDB et images.
  - Les nouveaux cas du format ont aussi leurs tests.
- **Non inclus :** migration officielle des installations existantes, signature officielle (propriétaire) et retrait du Go propre à TMDB. Non essayé dans le navigateur.

## 0.0.109 — domaine des bandes-annonces garanti (E3, lot 2b)

Correction de la 0.0.108 demandée par la revue (Refs #8).
- **Problème.** Une adresse de bande-annonce déclarée sans séparateur (`https://videos.exemple.invalid`) était acceptée. La clé fournie par le module prolongeait alors le nom de domaine (`…invalidevil`). Il s’agit d’un lien proposé à l’utilisateur. Aucune requête du serveur vers ce domaine ni aucune fuite de secret n’ont été démontrées.
- **Format.** `watch` doit finir par `/`, la clé occupant un segment du chemin, sans paramètres. Il peut aussi finir par `=` dans ses paramètres, la clé en étant la valeur. Tout autre modèle est refusé : sans séparateur, segment ouvert, paramètre sans `=`, paramètres vides.
- **Adaptateur.** Seconde barrière : l’adresse finale est analysée, et son schéma comme son domaine doivent être ceux qui sont déclarés, sans identifiants ni fragment.
- **Tests.** Reproduction de la revue (modèle refusé, et refus par l’adaptateur même pour un modèle qui aurait échappé au format) ; formes valides dans le chemin et dans les paramètres. Non essayé dans le navigateur.

## 0.0.108 — fonctions déclarées de l’adaptateur générique (E3, lot 2b, étape 1)

Première étape de la migration de TMDB (Refs #3) : les contrats dont TMDB a besoin deviennent des déclarations du paquet, exécutées par l’adaptateur générique.
- **Format** (`packageformat.ValidateGeneric`, `minCore` 0.0.108) :
  - découverte et rangées (`discovery`), personnes et affiches (`provider.catalogue`) par `metadata.video-catalog.v1` ;
  - routes d’identifiants (`identifiers`) ;
  - liens vidéo (`provider.videos` : adresse fixe suivie d’une clé, miniature sur une source d’images déclarée).
- **Serveur** (`provider_generic_catalogue.go`, sans nom de fournisseur) :
  - découverte, rangées, personnes, affiches et identifiants, relus sur le paquet appelé ;
  - bandes-annonces et miniatures dans la forme déclarée. Une fonction non déclarée n’est ni annoncée ni exécutée.
- **Démonstration :** le paquet d’exemple déclare toutes ces fonctions ; la source fictive les sert.
- **Tests :**
  - parcours complet par les routes normales, et refus après une mise à jour sans déclarations ;
  - forme des bandes-annonces ;
  - cas refusés du format.
- **Non inclus :** module TMDB porté sur ces contrats, migration officielle et retrait du Go propre à TMDB (étapes suivantes du lot 2b). Non essayé dans le navigateur.

## 0.0.107 — accord réseau après réinstallation (E3, lot 2a)

Correction de la 0.0.106 demandée par la revue.
- **Réinstallation.** L’accord réseau est conservé au retrait, avec les réglages du module. Un paquet réinstallé avec une autre source en héritait, car le contrôle des adresses ne s’appliquait qu’à une mise à jour. Désormais, toute installation sans paquet en place, première installation comme réinstallation, retire l’accord conservé dans la même transaction : le fournisseur démarre sans accès réseau jusqu’au nouvel accord de l’administrateur. La clé saisie avant le retrait reste conservée. Cela vaut aussi pour TMDB : son accord d’origine n’est donné qu’à la composition initiale, et un TMDB retiré puis réinstallé attend un nouvel accord. Les tests qui réinstallent TMDB pendant leur préparation donnent cet accord explicitement.
- **Test de collision renforcé.** Le module de démonstration peut annoncer une autre identité (`module-autre.wasm`, construit par `project.mjs check`). Le test de collision entre fournisseurs génériques passe ainsi le test de démarrage et vérifie précisément l’erreur de propriété. Le même programme sous un nom de module distinct s’installe.
- Tests : reproduction de la revue (retrait puis réinstallation avec une autre source, ou la même) ; collision. Non essayé dans le navigateur.

## 0.0.106 — identité des modules et accord réseau (E3, lot 2a)

Corrections de la 0.0.105 demandées par la revue, avant la migration de TMDB.
- **Identité des modules.** Un paquet signé pouvait déclarer le module d’un autre fournisseur (par exemple `mosaune.tmdb-search`) et remplacer son code dans le registre. Désormais :
  - une table `provider_modules` (schéma 54) lie durablement chaque module à son fournisseur, y compris après un retrait, puisque réglages, clés et accords sont conservés ;
  - dans la transaction d’écriture, l’installateur refuse un module lié à un autre fournisseur, ou déjà inscrit au registre sans lien, par exemple un composant ;
  - le profil générique refuse aussi l’espace de noms officiel `mosaune.*`. La migration lie les paquets existants, version précédente comprise, et le module de TMDB.
- **Accord réseau.** Une mise à jour pouvait changer l’adresse d’une source en gardant l’accord donné pour l’ancienne. Désormais, toute adresse nouvelle ou modifiée, lors d’une mise à jour ou d’une restauration, retire l’accord dans la même transaction. Rien n’est envoyé à la nouvelle adresse avant un nouvel accord. Les mêmes adresses conservent l’accord. Les accords par source viendront avec le lot 3.
- Tests : reproductions de la revue (prise du module TMDB même avec un profil permissif, module partagé par deux fournisseurs, avant et après retrait, changement d’adresse) ; adresses inchangées ; restauration ; migration 54.
- Non essayé dans le navigateur.

## 0.0.105 — adaptateur générique des fournisseurs (E3, lot 2a)

- **Adaptateur générique `metadata.v1`** (`server/provider_generic.go`) : un fournisseur inconnu du serveur fonctionne depuis les seules déclarations de son paquet signé (identité, types servis, module, réglages, sources, images). Aucun code du serveur ne nomme ce fournisseur ; le code de test du lot 1 est retiré.
- Le module ne parle au réseau que par le service `metadata.http.v1` (`get` sur une source JSON déclarée). L’hôte ajoute la clé, borne chemin, paramètres, taille, délai et nombre d’appels (2 par recherche, 6 par fiche), et refuse la source d’images, la clé d’authentification dans les paramètres et toute autre opération.
- Fiches validées par les contrats versionnés puis recopiées champ par champ ; provenance et adresses d’images écrites par l’hôte. Les bandes-annonces ne font pas encore partie de ce contrat.
- Installation d’un nouveau fournisseur par `POST /api/v1/provider-package-installs/preview|install`. Il démarre en pause, accès réseau refusé jusqu’à l’accord de l’administrateur, et il est recomposé au redémarrage. Les identités `tmdb` et `musicbrainz` sont réservées. L’écran d’import propose « Nouveau fournisseur ».
- `packageformat` : déclaration `provider` et profil `ValidateGeneric` (Mosaune 0.0.105 minimum). Le profil TMDB refuse cette déclaration ; ses paquets sont inchangés.
- La liste des fournisseurs du catalogue est maintenant protégée, puisqu’un fournisseur peut y être ajouté pendant le fonctionnement.
- Module de démonstration : recherche et fiches d’une source fictive (`*.exemple.invalid`) ; manifeste publié dans `extension-kit/examples/provider/manifest.json`.
- Tests : parcours complet par les routes (aperçu, installation, activation, accès, réglages, recherche, identification avec affiche et participants, langue, mise à jour, restauration, désactivation pendant un appel, redémarrage, retrait) ; refus des requêtes non déclarées ; profil générique ; tests du lot 1 adaptés.
- Reste du lot 2 : TMDB puis MusicBrainz sur cet adaptateur. Non essayé dans le navigateur.

## 0.0.104 — installateur générique : état revérifié à l’écriture (E3, lot 1)

- Correction de la 0.0.103 : l’état attendu (paquet installé, version précédente pour une restauration) était vérifié avant de préparer le module, mais pas de nouveau au moment d’écrire. Une installation pouvait donc écraser un paquet enregistré entre-temps par une autre opération, sans conflit et sans garder de version précédente.
- Le paquet et la version précédente sont maintenant relus dans la transaction d’écriture, avant toute modification du paquet, du registre ou des réglages. Le moindre changement annule l’opération entière, sans dépendre d’un verrou propre à l’adaptateur.
- Tests : reproduction de la revue ; installation concurrente sur un emplacement vide ; retrait pendant une mise à jour (rien n’est recréé) ; restauration dont la version précédente change ; registre inchangé après un refus.
- Non essayé dans le navigateur.

## 0.0.103 — installateur générique des paquets fournisseurs (E3, lot 1)

- E2 est clos. L’audit E3 publié (`docs/architecture/E3-AUDIT.md`) contient les décisions du propriétaire : clé officielle seule par défaut, MusicBrainz vers l’adaptateur générique, connecteurs dans E3, source de démonstration fictive locale.
- **Installateur générique** (`server/provider_package_host.go`) : un paquet et sa version précédente par fournisseur, signature vérifiée avec les clés de confiance, règles communes du format puis profil propre à l’adaptateur, test de démarrage lié à l’identité du fournisseur. Le registre, les réglages (enregistrés sous l’identité du module) et les autorisations sont écrits dans une même transaction. Restauration et retrait sont inclus.
- `packageformat` : `ValidateCommon`, `ParseSigned` (liste de clés, aucune clé = aucune confiance) et `CreateWith`. Le format TMDB est inchangé.
- TMDB utilise cet installateur ; son comportement est inchangé.
- Module WASM de démonstration (`extension-kit/examples/provider`), compilé en deux versions par `project.mjs check`.
- Tests : second fournisseur installé par les routes normales (aperçu, installation, réglages, mise à jour, restauration, test de démarrage refusé, retrait), clé conservée, TMDB intact, clé non reconnue refusée.
- **Limite :** l’adaptateur du second fournisseur est encore du code de test ; l’indépendance complète demande le lot 2. Non essayé dans le navigateur.

## 0.0.102 — l’association d’album respecte la reconnaissance (E2, lot 6)

- Correction de la 0.0.101 : l’association manuelle d’un morceau à un album contournait les décisions des modules. Elle acceptait un fichier `local` ou sans décision.
- L’association est maintenant traitée comme une identification manuelle, sans exception. Chaque fichier du groupe doit l’autoriser ; un seul refus annule toute l’opération, sans association partielle.
- La décision lue doit encore être celle qui est stockée au moment de l’écriture.
- Tests : reproduction de la revue par la vraie route HTTP (`local` et absence de décision), membre du groupe refusé, décision modifiée entre lecture et écriture, association autorisée toujours possible.
- Non essayé dans le navigateur.

## 0.0.101 — règles des séries déclarées par le module de reconnaissance (E2, lot 6)

- Nouveau contrat versionné `media.recognition.v2` : pour chaque fichier accepté, le module déclare l’œuvre à identifier (`work.title`), si le fichier en est une partie (`work.part`) et qui peut l’identifier (`identification` : `automatic`, `manual` ou `local`).
- **Automatique :** la file cherche ce titre. **Manuel :** le fichier est mis à vérifier, un choix explicite reste possible. **Local :** ni recherche ni choix manuel.
- Les trois règles Séries quittent le serveur (`family_rules.go` supprimé) : épisode → série, titre de recherche, plusieurs épisodes dans un fichier. Le serveur applique seulement ces décisions, sans nommer de type.
- Reconnaisseurs fournis Films, Séries et Musique en 0.2.0 (v2). La migration 53 met à jour une copie fournie intacte en 0.1.0 et garde son activation. Elle ne recrée pas un module retiré et ne remplace pas un module importé ; les anciennes archives ne sont pas modifiées.
- **Modules v1 :** toujours acceptés, mais leurs champs absents ne valent pas un choix. Leurs fichiers ne sont ni cherchés ni identifiables et ne créent pas d’œuvre. Ils sont comptés « à réanalyser » dans le suivi des fiches, avec une explication.
- La décision est enregistrée avec la fiche et conservée par l’enrichissement. Chaque analyse la remplace par celle du module choisi, sans toucher identification, choix manuels ni progression. Les fiches existantes la reçoivent au démarrage, par relecture des noms seulement.
- Une écriture fondée sur une décision modifiée entre-temps est refusée.
- Tests : règles Séries de bout en bout, ancien module v1, remplacement puis retour au v1, décision périmée refusée, migration 53, module désactivé pendant la relecture.
- Non essayé dans le navigateur.

## 0.0.100 — plus de liste « films et séries » dans le serveur (E2, lot 6)

- Demandes de téléchargement : le serveur vérifie qu’un connecteur sert le type demandé au lieu de nommer films et séries. La règle « un film n’a pas de saison » reste appliquée par le composant de demandes, qui la portait déjà ; le doublon du serveur est retiré.
- Choix d’affiche : les types concernés sont déclarés par les familles (`module.Posters`). Comportement inchangé avec les familles actuelles.
- `videoKind` est supprimé du serveur.
- Audit E2 : distinction entre règles métier Musique (déjà hors du noyau) et raccordement de leurs routes (E4/E5) ; proposition pour extraire les trois règles des séries, en attente de décision.
- Tests : déclarations d’affiches de remplacement, demande de film avec saison refusée par le composant, absence de noms de types vidéo dans les fichiers concernés.
- Non essayé dans le navigateur.

## 0.0.99 — profils : œuvres regroupées selon les familles (E2, lot 5)

- Les œuvres d’un profil sont regroupées selon les types déclarés par les familles, dans l’ordre des familles, au lieu de la liste « films, séries, musique » écrite dans la route. Un type qu’aucune famille ne déclare est ignoré. Comportement inchangé avec les familles actuelles.
- Message d’erreur neutre (« Œuvres de cette personne indisponibles »).
- Audit E2 : relevé des règles et listes encore figées et du jalon dont chacune relève.
- Tests : ordre des familles, famille ne déclarant plus les films, type inconnu ignoré ; absence de la liste dans `experience.go`.
- Non essayé dans le navigateur.

## 0.0.98 — playlists : types acceptés déclarés par les familles (E2, lot 4)

- Les fichiers acceptés par les playlists viennent de la déclaration des familles (`module.Playlists` ; Musique déclare la musique), au lieu de la règle « bibliothèque musicale » écrite dans le serveur. Routes, pochette et contrôle d’accès suivent la même déclaration. Comportement inchangé avec les familles actuelles.
- À l’enregistrement, le compte, la session et le droit de voir chaque fichier sont relus dans la transaction d’écriture : un accès retiré entre-temps refuse l’enregistrement (`403`, rien d’écrit).
- Messages neutres (type non accepté, aucune famille proposant des playlists). Les adresses `/api/v1/music/playlists` sont conservées.
- Tests : déclaration de remplacement (films acceptés, musique refusée), aucune déclaration (routes absentes), accès retiré par l’API administrateur pendant un enregistrement.
- Non essayé dans le navigateur.

## 0.0.97 — file de métadonnées pilotée par les familles (E2, lot 3)

- La file d’identification automatique traite les types que les familles déclarent (`module.Queued` : films et séries pour Films et séries, aucun pour Musique), au lieu d’une liste écrite dans ses requêtes, ses routes et la relance des erreurs. Comportement inchangé avec les familles actuelles.
- Messages neutres : « fournisseur compatible », « fiches en attente » (au lieu de « vidéo »).
- Règles de la famille Séries encore dans le noyau, isolées et nommées dans `server/family_rules.go` (à extraire) : recherche d’un épisode par le titre de sa série, fichier multi-épisodes laissé en vérification.
- Tests : déclaration de remplacement (musique traitée, films non), aucun type déclaré (rien traité, routes absentes), fournisseur désactivé pendant une recherche (fichier laissé en attente, sans échec ni écriture) ; absence de noms de types dans `metadata_queue.go`.
- Non essayé dans le navigateur.

## 0.0.96 — découverte : l’association manuelle prime sur l’identification

- Un fichier associé explicitement à une œuvre (par exemple un morceau rattaché manuellement à un autre album) n’est plus disponible que sur cette œuvre. Avant, il apparaissait aussi sur l’œuvre désignée par son identification ; ce défaut existait déjà avant la 0.0.95. L’identification ne sert que s’il n’y a pas d’association.
- Règle des épisodes : la généralisation de la 0.0.95 est annulée. Transformer un épisode en série (titre remplacé, résumé, distribution et genres effacés) est une règle métier de la famille Séries ; elle redevient réservée aux séries et est isolée et nommée (`server/family_rules.go`) dans la liste des travaux à extraire. Ce regroupement n’est pas une extraction.
- Correction de l’entrée 0.0.95 : l’identification rattachait déjà la musique avant la 0.0.95 ; seul le rattachement par lien explicite est nouveau pour la vidéo.
- Test : association contradictoire avec l’identification (reprise du test de la revue).
- Non essayé dans le navigateur.

## 0.0.95 — découverte : rattachement des œuvres identique pour tous les types (E2, lot 2)

- Un fichier appartient à une œuvre s’il y est lié explicitement ou si sa propre identification la désigne, pour tous les types. Avant : l’identification valait pour tous les types, mais les liens explicites seulement pour la musique. *(Entrée corrigée en 0.0.96 : elle présentait à tort le rattachement de la musique par identification comme nouveau.)*
- ~~Des métadonnées d’épisode désignent l’œuvre entière quel que soit le type.~~ Annulé en 0.0.96 : règle de la famille Séries, à extraire.
- L’actualisation d’une fiche suit le format déclaré par le fournisseur (`DetailVersion`) au lieu des noms TMDB et MusicBrainz écrits dans le serveur. Une fiche déjà détaillée d’un fournisseur indisponible s’affiche telle qu’enregistrée, sans tentative d’actualisation.
- La raison d’une suggestion utilise le mot de la famille : « Parce que vous avez écouté… » pour la musique.
- Message neutre lorsqu’aucune famille n’est active.
- Tests : rattachement par lien et par identification, identifiant identique dans un autre type, format de fiche déclaré, fournisseur désactivé pendant l’actualisation sans écriture, formulation musicale ; absence de noms de fournisseurs ou de types dans `discovery.go`.
- Non essayé dans le navigateur.

## 0.0.94 — association d’album : droits actuels et données de regroupement revérifiés

Corrige deux garanties annoncées en 0.0.93 et prises en défaut par la revue :
- Les droits sont relus dans la base au moment d’écrire, et non plus dans l’instantané de session pris au début de la requête. Un droit retiré, un compte désactivé, une session révoquée ou une visibilité modifiée pendant le calcul annule toute l’association (`403`, rien d’enregistré). Ces contrôles et l’écriture se font dans une même transaction (base à connexion unique).
- Une modification des métadonnées ne change pas la révision du fichier. Avant d’écrire, l’hôte compare désormais les données transmises au composant (fichiers visibles, noms, métadonnées, révisions) avec leur état actuel. Un morceau déplacé vers un autre album ou un fichier apparu pendant le calcul annule toute l’opération (`409`).
- Tests : métadonnées modifiées et fichier ajouté pendant le calcul ; droit retiré, accès retiré, compte désactivé et session révoquée ; retrait réel par l’API administrateur pendant l’association (route complète).
- Non essayé dans le navigateur.

## 0.0.93 — association d’album décidée par le catalogue musical (E2, lot 1)

- L’association d’un album local à une édition utilise le groupe calculé par le composant de catalogue musical choisi, au lieu de la règle du noyau (même album, même artiste). Sans composant actif et choisi, elle est refusée avec un message clair ; aucune règle de remplacement n’est utilisée.
- Une clé de groupe vide signifie « fichier seul » : seul le fichier choisi est associé.
- Groupe et écriture partagent la même session du composant : une désactivation, une mise à jour ou un autre choix pendant le calcul annule l’écriture. Droits d’édition et révision de chaque fichier sont revérifiés dans la transaction ; un fichier modifié annule toute l’association.
- Le fichier choisi n’a plus besoin d’un nom d’album dans ses informations : c’est le composant qui décide.
- Audit E2 : les playlists sont reclassées comme « mixtes » (la règle « fichiers musicaux uniquement » reste dans le noyau).
- Tests : remplacement du composant, clé vide, absence de composant, désactivation entre calcul et écriture (calcul neuf et cache), droits et révision.
- Non essayé dans le navigateur.

## 0.0.92 — réglages conservés entre versions, logo d’attribution déclaré (E1)

- `registerProviderSettingsFor` installe le schéma de réglages d’un paquet fournisseur pour son propre propriétaire ; TMDB et ses migrations figées passent par l’ancien nom inchangé. Testé avec un autre fournisseur : champ ajouté, champ retiré conservé mais masqué et non modifiable, retypage d’un champ rempli refusé sans effacement, retour à la version précédente, clé conservée et autre propriétaire intact.
- Le logo d’attribution est déclaré par le fournisseur (`attributionLogo`) au lieu d’être affiché pour l’identifiant `tmdb`. Serveur et interface n’acceptent qu’un fichier servi par Mosaune (`/nom.svg` ou `.png`), jamais une adresse externe.
- Limite : l’installateur de paquets fournisseurs reste propre à TMDB ; la preuve porte sur la couche de réglages qu’il utilise. E1 est clos après la CI verte de cette version ; la preuve de bout en bout avec un second fournisseur installé par paquet devient un critère obligatoire d’E3.
- Non essayé dans le navigateur.

## 0.0.91 — écrans des modules d’analyse décrits par l’hôte (E1)

- Chaque emplacement de composant (reconnaissance, catalogues, fiches, tags audio, demandes, résultats musicaux) a une description servie par le serveur (`server/extension_slots.go`) : nom, famille, textes de la fiche, accès annoncé à l’import, libellés, avertissement de retrait, messages et vues à prévenir. La liste des modules et l’aperçu d’import la transmettent.
- `RecognitionPackages.svelte` et `RecognitionImport.svelte` n’ont plus de branche par type de module ni de nom de connecteur ; un emplacement non décrit est signalé, jamais remplacé par la description d’un autre. Les noms des emplacements dans les familles reprennent cette description.
- Le composant « Demandes Radarr et Sonarr » s’appelle « Demandes de téléchargement ». Les résultats MusicBrainz n’affichent plus le texte d’un reconnaisseur de noms de fichiers.
- Tests : description complète de chaque emplacement, transmission par la liste et l’aperçu, choix des textes côté web et absence de branche par type dans ces écrans.
- Non essayé dans le navigateur.

## 0.0.90 — correction des réglages Téléchargements

- Régression de la 0.0.89 : le formulaire renvoyait le champ d’affichage `kind`, que le serveur refuse ; « Tester la connexion » et « Enregistrer » échouaient avec « Données invalides ». Le formulaire n’envoie plus que les champs acceptés, listés explicitement (`connectorPayload`). Le serveur garde sa validation stricte et détermine lui-même le type du connecteur.
- Tests : données réellement envoyées par le formulaire côté web, et côté serveur refus du champ `kind` puis acceptation de la réponse de réglages sans ses champs d’affichage.

## 0.0.89 — écrans Téléchargements sans nom de connecteur (E1)

- `acquisitionconfig.Connectors` devient la liste unique des connecteurs approuvés et de leur type de médias ; routes, suivi, contrôles de paquets et nettoyage la parcourent au lieu de nommer Radarr et Sonarr. Les migrations gardent leurs listes figées.
- Les réglages de chaque connecteur annoncent leur type de médias (`kind`). L’écran l’utilise pour ses libellés et ses dossiers ; un type inconnu est signalé, jamais deviné.
- Une seule carte « Téléchargements » remplace les cartes Radarr et Sonarr dans Extensions ; les textes ne citent plus de service.
- Tests : liste et type des connecteurs, type annoncé par la route de réglages, libellés web et absence de noms de connecteurs dans ces écrans.

## 0.0.88 — clés transmises intactes, saisie protégée pendant l’actualisation

- Ancienne route de clé : seul le contrôle « valeur vide » ignore les espaces ; la valeur enregistrée n’est plus rognée par l’hôte. La normalisation appartient au schéma déclaré (un champ `token` retire les espaces autour, un autre champ conserve la valeur telle quelle).
- Formulaire générique : une saisie commencée pendant un rechargement automatique n’est plus remplacée à l’arrivée de la réponse ; le formulaire conserve la saisie et signale que les réglages ont changé ailleurs. Un rechargement demandé (bouton, enregistrement, autre propriétaire) reste appliqué.
- Tests : valeur conservée sans normalisation déclarée, et décision à l’arrivée d’un rechargement côté web.

## 0.0.87 — clés et formulaires de réglages fiabilisés

- Ancienne route de clé : une valeur vide ou faite d’espaces est refusée, même si le champ déclaré l’autorise ; retirer une clé passe uniquement par `DELETE`. La clé est écrite par la liaison du fournisseur dans son champ secret déclaré : champ vérifié et champ enregistré ne peuvent plus différer, et un paquet remplacé entre-temps renvoie un conflit (409) au lieu d’être écrasé.
- Formulaire générique : il suit un changement de propriétaire de réglages, recharge un formulaire non modifié lorsque les réglages changent ailleurs, et signale sans les écraser les modifications non enregistrées. L’installation, la mise à jour, la restauration ou l’activation d’un paquet fournisseur prévient désormais les autres écrans ouverts.
- Tests : clés vides, champ d’enregistrement, et règle d’actualisation du formulaire côté web.

## 0.0.86 — réglages des fournisseurs déclarés (E1, première partie)

- L’écran « Affiches et fournisseurs » n’a plus de guide ni de champ de clé écrit pour TMDB. Chaque fournisseur affiche le formulaire de son schéma déclaré (étapes, liens, champs, retrait de clé, autorisations), via le composant générique déjà utilisé dans Extensions. La liste des fournisseurs annonce ce formulaire par `configurationOwner`.
- L’ancienne route de clé applique les règles du champ secret déclaré par le fournisseur au lieu des limites TMDB codées en dur ; un schéma indisponible refuse l’enregistrement, sans repli.
- La protection des réglages Radarr/Sonarr passe par `acquisitionconfig.ReservedOwner` au lieu de noms écrits dans la route générique.
- Tests : second fournisseur avec une clé plus courte que TMDB, normalisation, refus sans schéma, absence de fuite de la clé, propriétaires réservés et choix du formulaire côté web.
- Test d’interruption d’identification : attente de démarrage portée à 60 s, la compilation du module fournisseur pouvant dépasser 5 s sur une machine lente.
- Reste pour E1 : migrations de schéma entre versions d’un autre fournisseur, configuration des connecteurs et autres formulaires spécifiques (téléchargements, reconnaissance).

## 0.0.85 — dépôt organisé et dossier de reprise public

- Serveur Go regroupé dans `server/`, ressources embarquées dans `resources/`, documentation actuelle classée dans `docs/` et anciens essais isolés en archives. Chemins Vite, scripts, Docker et tests adaptés ; format des familles conservé.
- README synthétique, instructions AGENTS, état réel, décisions produit, arborescence obligatoire et roadmap couvrant extensions, lecteurs, NAS, clients, découverte et nouveaux médias. Les anciennes estimations ne valent pas validation de fin.
- Lanceurs Windows suivant la version du paquet, suppression du lanceur de laboratoire non produit par le pipeline actuel. Migrations et archives signées de compatibilité conservées.
- Contrôle automatique des chemins publiés, de la racine, des liens locaux et de motifs de secrets reconnaissables. Passe de confidentialité des fichiers courants et de l’historique accessible, périmètre et limites documentés.
- Validation locale : suites Go serveur/SDK, vet, Svelte et tests Node ; construction depuis une copie propre pour Windows et Linux amd64/ARM64, installation minimale et redémarrage. Les six archives de familles exportées restent identiques à la 0.0.84. Les conteneurs restent vérifiés par la CI du commit publié.

## 0.0.84 — images des fournisseurs extensibles

- La route des images utilise le contrat facultatif `ImageReferenceProvider`, au lieu d’une liste de noms TMDB/MusicBrainz. Chaque adaptateur valide ses références sans accès réseau et indique les types de médias auxquels elles appartiennent.
- Le serveur contrôle la référence, les types annoncés, les médias activés et les permissions du compte avant de consulter le cache. Un fournisseur mixte ne donne plus accès à toutes ses images sur la seule base d’un type autorisé.
- TMDB et MusicBrainz utilisent ce même contrat avec leurs formats existants. Les portraits, saisons, pochettes et miniatures conservent leurs URL ; stockage et normalisation restent communs.
- Tests avec deux autres sources : isolation des caches, comptes limités, référence invalidée après mise en cache, données non graphiques, maintien des images conservées après désactivation et refus d’une réponse tardive après réactivation.
- Les adaptateurs restent du code hôte approuvé. Les réglages spécifiques et la distribution indépendante des adaptateurs restent à terminer.

## 0.0.83 — correction d’association musicale extensible

- Nouveau contrat facultatif `AlbumMatchProvider` et route nommée par fournisseur. Recherche par titre/artiste ou édition précise ; le serveur conserve les permissions, les secrets, le cycle de vie et le stockage partagé.
- MusicBrainz possède désormais sa validation de liens et sa recherche d’éditions dans son adaptateur. L’ancienne URL reste un alias compatible ; aucun repli implicite sur cette source dans la nouvelle route.
- La fenêtre de correction utilise la capacité réelle `albumMatches`, propose le choix entre plusieurs sources et indique leur absence. Les champs ne sont plus imposés au nom de MusicBrainz.
- Tests avec un autre fournisseur : identité des résultats, remplacement d’un résumé par une édition détaillée, pagination, données invalides, droits des comptes, fournisseur désactivé et absence d’écriture après désactivation pendant un appel.
- Vérifications Go, Svelte et Node réussies, constructions Windows/Linux amd64/ARM64 et installation minimale testées. Archives des familles inchangées. Les adaptateurs restent du code hôte approuvé ; la route des images et certains réglages spécifiques restent à découper.

## 0.0.82 — profils dirigés par les capacités des fournisseurs

- La page de profil ne choisit plus MusicBrainz par son nom : elle utilise les capacités réellement implémentées et l’état du fournisseur. Un seul fournisseur disponible est proposé automatiquement ; plusieurs demandent un choix explicite.
- Les profils et collaborations utilisent des intitulés communs. Sans fournisseur disponible, les albums locaux restent accessibles. Les candidats conservent le fournisseur qui les a produits.
- L’identification d’artiste exige l’accès à la musique, y compris pour un fournisseur prenant aussi en charge les films. Les appels suivent le cycle de vie du fournisseur ; une réponse arrivée après désactivation puis réactivation est refusée.
- Tests avec un autre adaptateur, fausses déclarations de capacités, permissions et désactivation pendant un appel. Constructions Windows/Linux amd64/ARM64, démarrage minimal et archives médias inchangées vérifiés.
- Les adaptateurs restent approuvés et embarqués. La correction d’association musicale et la route des images ont encore des traitements spécifiques à extraire.

## 0.0.81 — distribution dirigée vers le fournisseur

- Les adaptateurs déclarent explicitement les identifiants de paquets qu’ils prennent en charge depuis les dépôts. Le catalogue distant ne choisit pas un moteur ni une clé de confiance.
- Résolution du gestionnaire avant téléchargement, refus d’un choix absent ou ambigu, puis vérification du paquet par son adaptateur. Empreinte du fichier et concordance complète avec la fiche du dépôt restent obligatoires.
- Le catalogue affiche les versions installées de tous les gestionnaires chargés. L’interface utilise le fournisseur confirmé par le serveur pour l’aperçu, l’installation et le retour vers sa fiche ; aucun repli automatique TMDB.
- Tests d’un deuxième format signé avec sa propre clé, du parcours dépôt → aperçu → installation, des permissions, des conflits et des signatures invalides. Les formats de catalogue et archives médias restent inchangés.
- Les adaptateurs sont toujours du code hôte approuvé. Cette étape ne permet pas à un dépôt de télécharger et charger un nouvel adaptateur natif.

## 0.0.80 — interface commune des fournisseurs

- La page Extensions ne réclame plus systématiquement le moteur et le paquet TMDB. Elle affiche les fournisseurs présents et leurs commandes réelles ; une composition sans fournisseur n’empêche plus le chargement des réglages.
- Une fiche commune gère l’activation, le module, le paquet et le formulaire déclaré. Les états de paquet sont chargés à l’ouverture et les réponses anciennes sont écartées lors d’une actualisation.
- Import local avec sélection du fournisseur, aperçu réinitialisé lors d’un changement et utilisation des routes nommées. Panneaux d’installation, restauration et retrait sans textes ni chemins TMDB imposés.
- Commande générique du module, réservée aux administrateurs, avec refus des valeurs absentes et des adaptateurs sans cette capacité. Ancienne commande TMDB conservée vers les mêmes contrôles.
- Tests de capacités et permissions avec un autre adaptateur, contrôles TMDB réels, états d’interface et démarrage sans fournisseur. Les archives médias et le format pilote restent inchangés ; distribution distante indépendante encore à terminer.

## 0.0.79 — gestion de paquets indépendante du fournisseur

- Contrat de gestion commun pour les adaptateurs fournisseurs : état, vérification, installation, restauration et retrait. Le routeur ne lit plus directement la table TMDB ni sa clé de signature.
- Routes adressées par identifiant de fournisseur et liste des gestionnaires réellement disponibles. Les adaptateurs sans cette capacité ne sont pas proposés ; aucune déclaration de manifeste ne suffit à ouvrir des droits.
- Anciens chemins TMDB conservés vers les mêmes contrôles. Exemples, signature et restauration TMDB regroupés dans son adaptateur. Permissions administrateur, limite d’archive, confirmations par empreinte et refus des états périmés conservés.
- Tests d’un second adaptateur et d’isolation entre fournisseurs, plus vérification des vrais paquets signés TMDB. Le format pilote et les écrans spécifiques restent à généraliser ; aucune nouvelle extension visible ni modification des archives médias.

## 0.0.78 — composition minimale au lancement

- L’option `-providers` et la variable `MOSAUNE_PROVIDERS` choisissent les adaptateurs chargés : `tmdb,musicbrainz` par défaut, un seul ou `none`. Les valeurs inconnues ou répétées sont refusées avant ouverture du catalogue. Les adaptateurs exclus ne sont pas construits.
- Ce filtre s’applique à chaque lancement ; il ne supprime ni paquets, ni clés, ni préférences existantes. La composition initiale des familles reste un choix distinct, appliqué uniquement à une nouvelle installation.
- Parcours authentifié testé sans fournisseur ni famille : compte administrateur, paramètres, ajout de Musique, lecture des tags d’un MP3 et redémarrage. Un test supplémentaire lance le véritable exécutable et vérifie les options, leur priorité sur l’environnement et la conservation de cette installation. Ce test rejoint la vérification Linux sur GitHub.
- Windows et les deux cibles Linux compilées ; six archives familles inchangées. Aucun changement de protocole. Les adaptateurs et programmes fournis restent embarqués dans le binaire : leur distribution indépendante n’est pas déclarée terminée.

## 0.0.77 — services liés aux composants installés

- Contrat hôte commun de dépendance à un emplacement de composant sélectionné, sans imposer l’identifiant du programme fourni. Disponibilité, démarrage d’opération et enregistrement final utilisent le cycle de vie commun des exécutables.
- MusicBrainz n’est plus annoncé actif quand son composant est absent, désactivé ou en mode de secours. Installation et réactivation sont prises en compte sans redémarrage ; un remplacement sélectionné fonctionne après retrait du composant fourni.
- Une opération garde son composant et son autorisation de terminer jusqu’à l’enregistrement des résultats, même après fermeture du lecteur de réponses. Désactivation, retrait ou changement de sélection annulent les anciens résultats ; une réactivation ne les ressuscite pas. Une mutation échouée ne les annule pas.
- Correction des échecs GitHub de 0.0.76 : sur une base neuve, la migration des réglages Radarr/Sonarr ne les crée plus avant l’installation de leur composant. Cela évite une suppression/récréation et des compteurs de révision artificiels. Les bases existantes gardent leur parcours et leurs révisions.
- Aucun changement de protocole ni nouvelle archive média. Les adaptateurs restent du code hôte approuvé ; cette étape ne rend pas arbitraires les services réseau ni ne retire tous les adaptateurs du binaire.

## 0.0.76 — composition initiale des familles médias

- Les migrations créent les tables sans installer les composants médias d’office sur un nouveau catalogue. La composition initiale est mémorisée séparément des choix de fournisseurs.
- Films, Séries et Musique sont installables seuls, ensemble ou absents dès le départ. Le planificateur et l’application transactionnelle des familles sont partagés avec les opérations d’administration ; aucun second catalogue de composants à maintenir. Les composants communs ne sont installés qu’une fois.
- Toutes les familles initiales, leurs écrans, choix de composants et marqueur de réussite sont validés ensemble. Un échec sur la deuxième famille annule aussi la première ; une reprise conserve la sélection d’origine. Les installations existantes, pauses et retraits ne sont pas modifiés.
- Le choix de l’écran d’une famille est désormais enregistré par son installation, sans dépendre d’une ancienne migration.
- Options de premier lancement : -initial-media films,series,music (ou none), variable MOSAUNE_INITIAL_MEDIA, -initial-home=false pour omettre l’accueil. Aucun effet de réinstallation sur un catalogue existant. Schéma 52, composants et archives médias inchangés.
- Les fournisseurs restent choisis séparément ; les adaptateurs hôte, tables communes et programmes fournis restent dans le binaire. Cette étape ne prétend pas terminer le noyau minimal ni les lecteurs.

## 0.0.75 — installation initiale des fournisseurs

- La première composition est enregistrée avant les migrations. Les fonctions d’installation des fournisseurs sélectionnés et leur validation finale sont exécutées dans une même transaction ; un échec ne laisse pas de paquet partiellement installé.
- Une reprise conserve la sélection initiale, même si les valeurs par défaut du programme changent. Un fournisseur requis manquant ou une sélection illisible bloque explicitement la reprise.
- Une nouvelle composition vide ne crée aucun paquet, réglage, autorisation ni entrée de registre TMDB. Revenir ensuite au programme habituel ne l’installe pas silencieusement ; une installation manuelle requiert ses autorisations explicites.
- Les installations existantes conservent leurs paquets, retraits, pauses, clés et refus d’accès. La composition classique continue de fournir TMDB. Schéma 51 ; aucune nouvelle archive média nécessaire.
- Ce choix reste un point d’entrée interne testé, pas encore un assistant d’installation ni un noyau entièrement vide. Les autres familles et leurs migrations restent à découpler.

## 0.0.74 — composition et démarrage des fournisseurs

- Le catalogue ne construit plus TMDB/MusicBrainz et ne lit plus leurs paramètres privés au démarrage. La composition officielle est séparée ; chaque adaptateur initialise et ferme ses ressources par le même contrat.
- Validation préalable des identifiants, refus des doublons et publication de la liste uniquement après réussite complète. Erreur, annulation ou identité incohérente ferment les instances créées dans l’ordre inverse, y compris celle qui échoue ; les erreurs de fermeture sont conservées.
- Une instance TMDB arrêtée annule ses requêtes et refuse les résultats tardifs sans modifier ses préférences persistantes. L’état enregistré illisible provoque un échec explicite, sans réactivation silencieuse.
- Tests d’un catalogue avec un autre fournisseur ou sans fournisseur. Cela ne constitue pas encore le noyau seul : migrations, installation des composants et distribution indépendante restent à découpler.
- Pas de nouveau paquet média ni de changement de lecteur.

## 0.0.73 — autorisations communes aux fournisseurs

- Les routes des accès, l’affichage de leurs descriptions et la commande d’activation ne sélectionnent plus TMDB en dur. Des capacités optionnelles relient chaque adaptateur à son propriétaire et au cycle de vie de ses appels.
- Révocation partagée : enregistrement atomique avant annulation, sérialisation avec les résultats en cours, refus des formulaires périmés et des opérations non exécutables par l’hôte. Une réautorisation ne réactive pas les anciennes requêtes.
- Les contrôles de l’interface reprennent les libellés de l’adaptateur ; seuls les services demandés et pris en charge sont proposés. Une ligne de registre seule ne crée pas d’autorisation modifiable.
- Vérification conteneur corrigée : la version attendue du paquet TMDB fourni est 0.8.0. L’ancien contrôle attendait encore 0.7.0 et faisait échouer la CI de 0.0.72.
- Pas de nouveau paquet média. Les destinations et adaptateurs spécialisés, les dépendances complètes et la validation du noyau seul restent à terminer.

## 0.0.72 — configuration des fournisseurs par capacité

- Les routes communes de réglages et de clés délèguent à des interfaces optionnelles d’adaptateurs hôte, sans branche spéciale selon le nom TMDB. Un second adaptateur avec un autre propriétaire et un autre champ secret est testé par les routes HTTP.
- Schéma signé et valeurs publiques lus dans le même instantané. Écritures atomiques, contrôle du paquet courant et de la révision ; chaque remplacement, retrait et réinstallation invalide les anciens formulaires, même avec un schéma identique.
- Aucun formulaire de remplacement si le paquet est absent ou corrompu. Après retour arrière, les valeurs propres à la version plus récente sont conservées pour une future mise à jour, mais ne sont ni affichées ni modifiables.
- Aucun nouveau paquet média requis ; les programmes installés restent compatibles. L’adaptateur TMDB consomme encore sa clé partagée : cette étape ne supprime pas les derniers adaptateurs spécialisés ni ne termine le noyau seul.

## 0.0.71 — correspondances d’identifiants dans les fournisseurs

- La recherche de l’identifiant TVDB d’une série dépend du manifeste signé du fournisseur : source, chemin et champ de réponse sont remplaçables sans modifier le serveur.
- Contrat commun par type de média et espace d’identifiants, validation des chemins et valeurs, accès réseau borné, cache et annulation conservés.
- TMDB 0.8.0 distribué dans le catalogue ; installé sur une nouvelle instance. Une installation existante garde son paquet et peut le mettre à jour depuis Extensions.
- Désactivation/retrait bloquent les résolutions distantes ; les identifiants propres déjà enregistrés restent utilisables hors ligne. Les anciens paquets sans correspondance ne déclenchent aucune recherche intégrée.
- Messages de suivi allégés pour les grandes séries : valeurs vides omises à l’envoi puis restaurées au décodage, sans changer le protocole installé ni les limites de temps ou de mémoire.
- L’interface fournisseur complète et le démarrage avec le seul noyau restent à terminer. Aucun changement des lecteurs ni déploiement NAS.

## 0.0.70 — cycle de vie des réglages partagés

Les configurations Radarr/Sonarr suivent désormais l’installation réelle du composant de demandes : désactivation et remplacement conservent les réglages ; retrait du dernier composant les supprime dans la même transaction. La réinstallation repart sans clé ni destination, avec une révision supérieure pour empêcher la réutilisation des anciens formulaires. Le stockage commun conserve uniquement un compteur technique par propriétaire retiré, aucun secret. Migration50, branchements installation intégrée/import/archives groupées. Catalogues, médias et historique de demandes sont conservés ; aucun téléchargement distant n’est annulé. Protocole acquisition0.10.0 inchangé. Familles18.x publiées : la recompilation d’une dépendance commune change l’empreinte du composant Musique ; les archives précédentes restent immuables.

## 0.0.69 — disponibilité locale pilotée par l’extension

Acquisition 0.10.0 fournit local-availability : elle rapproche les épisodes importés des plages d’épisodes présentes dans les fichiers lisibles. Le serveur conserve les contrôles de bibliothèque, identité et ouverture réelle, puis vérifie que le composant ne réclame aucune disponibilité sans preuve. Calcul borné sans expansion des plages, dédoublonnage et saison exacte. Migration49 conservatrice, familles17.x. Remplacement après redémarrage, désactivation, protocole absent et retrait d’un fichier déjà identifié testés. Les réglages au retrait et l’autonomie complète des connecteurs restent à achever.

## 0.0.68 — association des imports extensible

Acquisition 0.9.0 expose un plan de lecture des fichiers importés et une sélection de candidats sans chemins privés. L’hôte vérifie les chemins, identités, doublons et saisons avant toute priorité de métadonnées. Les fichiers multi-épisodes restent confiés à la vérification habituelle. Migration conservatrice 48, familles 16.x ; remplacement, désactivation et absence de protocole testés. La vérification finale de disponibilité locale et l’autonomie complète des connecteurs restent à achever.

## 0.0.67 — préparation des demandes pilotée par l’extension

Acquisition 0.8.0 déclare le connecteur, l’ordre des lectures préalables, la recherche ou le refus des médias absents et les libellés de secours. Le plan est exigé avant tout appel distant de préparation. Le contrat commun résout côté hôte la destination privée et les saisons exactes ; identifiants, profils ou saisons incohérents sont refusés. La confirmation inclut aussi la révision persistante des réglages. Migration47 conservatrice, familles15.0/15.1. Les anciens remplaçants sans préparation doivent être mis à jour, sans repli natif. Le rapprochement des fichiers locaux, le retrait définitif des réglages et la généralisation à d’autres connecteurs restent à terminer.

## 0.0.66 — réglages des connecteurs dans le stockage commun

Radarr et Sonarr utilisent désormais `extension_configuration`, via un adaptateur hôte partagé dans le kit. Migration 46 atomique, retrait des anciennes copies de clés, conservation des destinations et de la pause, refus des données incompatibles et des conflits. Adresse et clé sont lues dans un même instantané. Le formulaire inclut la révision des réglages : une autre sauvegarde ou une pause invalide les anciens formulaires. Aucun secret transmis au programme invité. Le module acquisition 0.7.0 et les familles 14.x restent compatibles et ne sont pas republiés. Les prévisualisations, le rapprochement local et la suppression définitive des réglages partagés restent à découpler.

## 0.0.65 — collecte du suivi pilotée par le composant installé

Le composant acquisition 0.7.0 fournit un plan de lectures borné : épisodes, saisons et pagination de la file. Les objets privés sont projetés en observations typées par le contrat commun côté hôte. Limites dépassées et pages intermédiaires incomplètes arrêtent le suivi ; aucun repli natif si le composant est ancien. Migration45 conservant retraits, désactivations et remplacements ; familles14.0/14.1. Le stockage des réglages, les prévisualisations et le rapprochement local restent à extraire. Le budget global des tests du serveur passe de20 à30minutes : la suite Windows précédente avait atteint sa limite globale pendant un test lancé depuis4secondes, sans échec d’assertion signalé.

## 0.0.64 — programme d’envoi fourni par l’extension

Le composant acquisition 0.6.0 construit les actions, les champs et les références nécessaires aux créations, mises à jour, surveillances et recherches. Le serveur valide leur périmètre puis résout les destinations et identifiants privés. Aucun envoi natif de secours ; un ancien composant doit être mis à jour. Les ressources existantes et les saisons non demandées sont préservées ; les épisodes dupliqués ou invalides sont refusés. Migration44, familles13.0/13.1. Le stockage de configuration et la préparation du suivi restent à extraire.

## 0.0.63 — formats des connecteurs dans le composant partagé

Le composant acquisition 0.5.0 déclare les champs JSON des réponses et des écritures, les objets imbriqués et les noms des recherches. Mosaune traduit ce format vers un vocabulaire commun sans transmettre les données privées au module. Les champs inconnus sont conservés, les grands entiers ne sont plus arrondis et les collisions/clé JSON dupliquées sont refusées. Une ancienne extension sans format exige une mise à jour, sans repli silencieux. Migration43 et familles12.0/12.1. La coordination métier et le stockage des réglages des connecteurs restent à extraire.

## 0.0.62 — formulaires des connecteurs déclarés par l’extension

Le composant partagé 0.4.0 fournit titres, instructions, libellés, ordre et limites des champs. Le serveur contrôle les sources des listes et les secrets, refuse les formulaires périmés avant le réseau et garde la pause accessible sans composant actif. Migration42, familles11.0/11.1. Les formats des objets API et la configuration métier restent à extraire.

## 0.0.61 — opérations réseau des connecteurs déclarées par l’extension

Le composant partagé 0.3.0 fournit les routes Radarr/Sonarr, leurs paramètres numériques, délais et limites de réponse. Le serveur appelle des opérations nommées et conserve les clés, le serveur et le sous-chemin configurés. Destinations absolues, traversées de chemins, changements de méthode et redirections sont refusés. Profil chargé une fois par session puis oublié ; désactivation et remplacement interrompent les appels. Migration41 et familles10.0/10.1. Un ancien remplaçant sans profil réseau exige une mise à jour, sans routes natives de secours. Les objets métier des API, formulaires et configuration restent à extraire.

## 0.0.60 — suivi des demandes remplaçable

Le composant partagé Radarr/Sonarr 0.2.0 interprète désormais les épisodes, les files de téléchargement et les fichiers locaux vérifiés : progression, blocages, importation et disponibilité partielle ou complète. Les observations et résultats sont bornés. Un ancien composant sans suivi doit être mis à jour, sans repli natif. Migration 40 avec désactivations, retraits et choix tiers conservés ; familles 9.0/9.1. Les échanges HTTP, les formulaires et le rapprochement des chemins restent intégrés.

## 0.0.59 — demandes de téléchargement remplaçables

Les familles Films et Séries partagent le composant Demandes Radarr et Sonarr. Son programme prépare les ajouts, les saisons surveillées et les recherches. Il peut être installé, remplacé, désactivé ou retiré depuis les composants de la famille. Un remplacement invalide une confirmation antérieure. La désactivation annule les échanges actifs, y compris le suivi.

Le serveur conserve les clés, les chemins existants, le contrôle des saisons autorisées et l’enregistrement préalable des demandes. Le transport HTTP et l’interprétation du suivi restent à extraire. Migration 39, familles fournies Films/Séries 1.1.0 et exemples 8.0/8.1 pour les contributeurs.

## 0.0.58 — sources musicales déclarées par l’extension

Le composant musical 0.4.0 fournit son profil de transport à travers le contrat describe-transport. MusicBrainz, Wikidata, Commons et les pochettes utilisent ses déclarations de sources, délais, limites et cache. Le serveur contrôle les destinations autorisées et conserve le stockage partagé.

La migration 38 met à jour le composant fourni 0.3.0 en conservant les choix d’activation. Les composants retirés, remplacés ou modifiés sont respectés. Les anciens modules utilisent leur politique historique. Les familles 7.0/7.1 distribuent le nouveau composant avec Mosaune 0.0.58 minimum.

## 0.0.57 — configuration et transport du paquet TMDB

Le paquet signé TMDB 0.7.0 déclare ses trois sources, leurs limites, la langue et la région du catalogue. Les anciens paquets restent lisibles ; les réglages personnels sont conservés lors d’un retour à une version antérieure. La migration ne remplace que l’archive d’origine 0.6.0 sans historique de remplacement.

## 0.0.56 — transport commun des fournisseurs

Validation locale : 214 tests serveur et 45 tests web réussis ; contrôles Go/Svelte, exécutables Windows/Linux amd64/ARM64 et paquet CasaOS construits. Les contrats du kit restent inchangés.

- TMDB, MusicBrainz et leurs sources d’images passent par un service HTTP commun : destinations autorisées, redirections contrôlées, limites de réponse, validation et cache partagé. Les contrats Wasm et les versions des familles restent inchangés.
- Attente de cadence interruptible, même quand une autre requête occupe la file. Les erreurs d’annulation conservent leur cause ; les résultats annulés ou invalides ne sont pas enregistrés dans le cache.
- Clé TMDB ajoutée uniquement à la requête sortante : les paramètres de l’appelant restent intacts, les clés du cache sont publiques. Messages d’erreur sans URL contenant le secret.
- Cadences conservées (TMDB 300 ms, MusicBrainz 1 100 ms), mêmes limites de réponse et enveloppe globale du cache. Les images déjà conservées ne sont pas supprimées.
- Le transport est un service du noyau, pas une nouvelle extension visible. Les adaptateurs, autorisations déclaratives de nouvelles sources et configurations restent à généraliser avant des fournisseurs entièrement indépendants. Aucun déploiement NAS.

## 0.0.55 — images musicales pilotées par l’extension

Validation : 208 tests serveur, 45 tests web, tests du kit, contrôles Svelte/Go et trois exécutables réussis. Essai HTTP sur installation neuve avec composant 0.3.0, désactivation/réactivation et redémarrage vérifiés. Aucun déploiement NAS.

- Le composant Musique décide des sources et replis pour les pochettes et portraits ; il interprète les relations MusicBrainz, les images Wikidata/Commons et les crédits. Cette logique n’est plus compilée dans le noyau.
- Contrat visual/describe-visuals v1 avec état opaque, plans contrôlés, six étapes maximum et délais bornés. Les images binaires restent hors du programme Wasm. Aucun accès réseau direct ou nouvelle carte d’extension.
- Désactivation : requêtes en cours annulées, images déjà conservées disponibles même après expiration, aucun résultat négatif enregistré du fait de la pause. Le cache reste commun.
- Composant fourni 0.3.0, migration 36 conservant états, retraits et remplaçants. Nouveaux exemples de familles 6.0/6.1 ; anciens paquets publiés inchangés.
- Le transport HTTP, la cadence, la configuration et les adaptateurs restent à généraliser. Aucun déploiement NAS.

## 0.0.54 — requêtes musicales pilotées par l’extension

Validation locale : 205 tests serveur, 45 tests web, tests du kit et contrôles Svelte/Go réussis. Après le dernier ajustement de migration, contrôles musicaux ciblés et compilation des trois exécutables relancés avec succès.

- Le composant musical prépare les recherches et leurs paramètres : albums, correction titre/artiste, artistes, éditions, discographies et prochaines sorties. Les expressions MusicBrainz quittent les parcours correspondants du noyau.
- L’hôte valide le plan avant tout appel : chemins relatifs bornés, identités, paramètres et pagination ; aucune URL, méthode, clé ou en-tête arbitraire. Le transport, les images et le cache restent à extraire.
- Migration 35 du composant fourni 0.1.0 vers 0.2.0, avec état et sélection conservés. L’identité réservée, l’absence d’import et l’intégrité des octets enregistrés sont vérifiées ; les compilations officielles avec différentes versions de Go sont prises en charge. Les remplaçants externes restent choisis et doivent annoncer le protocole de requêtes v1 ; aucune implémentation native de secours.
- Archives d’exemple 5.0/5.1 et guide du contrat mis à jour ; les anciens fichiers publiés sont immuables.
- Compilation des programmes intégrés commune à Docker et aux builds locaux, à partir des fichiers déclarés dans Go. Corrige l’échec Docker 0.0.53 qui omettait music-results ; les validations Windows/Linux de cette version avaient réussi.

## 0.0.53 — interprétation MusicBrainz dans un composant remplaçable

Validation : 203 tests serveur réussis (dont 17 relancés après adaptation des scénarios de migration), 45 tests web, tests du kit, contrôles Svelte/Go et trois exécutables construits. Essai HTTP sur installation neuve : désactivation/réactivation du composant et redémarrage vérifiés. Aucun déploiement NAS.

- Albums, éditions, pistes, crédits et artistes sont interprétés par un programme Wasm installé dans la famille Musique. L'implémentation Go correspondante n'est plus liée au noyau.
- Contrat metadata.music-results.v1, validation à l'entrée et à la sortie, absence de service réseau ou d'accès aux fichiers pour le programme. Le serveur conserve le transport MusicBrainz, le cache et les images : le fournisseur n'est pas encore entièrement extrait.
- Désactivation/retrait sans repli natif, annulation des opérations actives, choix d'un paquet externe et conservation du cache commun. Migration 34 : les choix musique désactivés ou absents restent respectés ; aucune réinstallation au redémarrage après retrait.
- Regroupement dans Musique ; exemples de familles 4.0/4.1 avec versions minimales adaptées. Les archives publiées précédemment ne sont pas remplacées.
- Réponses JSON limitées à 512 Kio pour ce composant, enveloppe 1 Mio et mémoire linéaire plafonnée à 64 Mio, sans changement des plafonds globaux. Une réponse trop volumineuse échoue explicitement et conserve les métadonnées existantes.
- Test des conteneurs corrigé : la version attendue du paquet TMDB initial est 0.6.0. C'était la cause de l'échec du contrôle conteneur 0.0.52, après réussite des tests Windows/Linux.

## 0.0.52 — découverte déclarée par le paquet TMDB installé

Validation : 201 tests serveur réussis (dont 10 contrôles réseau relancés après autorisation de l’environnement), 45 tests web, Svelte sans erreur ni avertissement, tests du kit et analyses Go réussis. Trois exécutables construits ; essai HTTP sur installation neuve avec le paquet signé 0.6.0 et redémarrage réussi. Aucun parcours navigateur ni déploiement NAS.

- TMDB 0.6.0 emporte ses recherches, suggestions et sélections dans son manifeste signé. Le serveur lit le paquet installé ; mise à jour, retour arrière, retrait et redémarrage suivent sa déclaration.
- Une déclaration vide reste vide. Les archives historiques restent compatibles et inchangées ; aucun paquet retiré n'est recréé. Une installation neuve reçoit TMDB 0.6.0, les installations existantes gardent leur version jusqu'à une mise à jour explicite.
- Cache borné à la petite déclaration, renouvelé selon l'empreinte du paquet ; aucune conservation supplémentaire du programme Wasm en mémoire. Vérification sous le verrou du moteur avant un appel de découverte.
- Aucune nouvelle carte d'extension, migration de base ou permission réseau. Les adaptateurs génériques, MusicBrainz et les connecteurs restent à extraire.
- [Vérifier cette étape](../archive/versions/ESSAYER-LE-PAQUET-TMDB-052.md).

## 0.0.51 — déclaration commune de recherche et de découverte

Validation : 200 tests serveur, 45 tests web, contrôles Svelte/Go et essai HTTP sur installation temporaire réussis. Trois exécutables reconstruits ; aucun déploiement NAS.

- Contrat discovery/v1 : types recherchables, libellés, suggestions similaires et sélections nommées, avec sélecteur de type ou de contributeur.
- Recherche sur plusieurs fournisseurs compatibles, jusqu’à six requêtes ; erreurs d’une source indépendantes des autres. Les messages et champs de recherche ne citent plus TMDB en dur.
- Les lignes de découverte ne connaissent plus MusicBrainz : le fournisseur indique si des contributeurs identifiés sont requis. Trois contributeurs visibles maximum, aucun nom deviné.
- Les écrans peuvent référencer une source et une sélection nommées sans liste spécifique aux fournisseurs dans le noyau. Le serveur refuse les fonctions non déclarées ; les déclarations n’accordent aucun droit réseau supplémentaire.
- Compatibilité de recherche pour les anciens adaptateurs sans déclaration, absence explicite respectée. Pas de migration de base ni nouvelle carte d’extension.
- Limite : déclarations livrées par les adaptateurs actuels, pas encore chargeables depuis tout paquet fournisseur externe. MusicBrainz et des services de découverte restent intégrés. [Guide](../archive/versions/ESSAYER-LA-DECOUVERTE-051.md).

## 0.0.50 — index de recherche fourni par les catalogues

Validation : 40 tests web, kit, contrôles Svelte/Go, quatre tests serveur ciblés et essai HTTP isolé réussis. Trois exécutables reconstruits. Suite serveur complète locale interrompue pour lenteur ; contrôles GitHub à consulter pour sa validation intégrale.

- Les composants de catalogue fournissent leurs candidats de recherche : groupe/fichier, titres, mots-clés, priorités et présentation. Films, Séries et Musique restent trois familles visibles.
- Recherche locale générique, accents neutralisés, plusieurs mots, titres exacts prioritaires, dédoublonnage des œuvres distantes contre groupes et fichiers locaux.
- Séries et épisodes, albums et morceaux peuvent être proposés séparément. Index fourni seulement à partir des métadonnées autorisées, sans nouvelles permissions ni moteur à chaque frappe.
- Migration SQLite 33 des seuls catalogues officiels installés 0.1 vers 0.2, conservant états et remplaçants. Les anciens composants gardent une recherche générique par nom de fichier ; un index explicitement vide est respecté.
- Exemple contributeur enrichi ; familles d’exemple 3.0/3.1 exigeant 0.0.50, sans écraser les archives publiques 2.x.
- La recherche distante, la découverte et les autres services métier restent à extraire. [Guide](../archive/versions/ESSAYER-LA-RECHERCHE-050.md).

## 0.0.49 — retour arrière coordonné des familles

Validation locale : 195 tests serveur réussis, 3 essais optionnels ignorés, 33 tests web, Svelte sans erreur ni avertissement, kit et analyses Go réussis. Exécutables Windows/Linux amd64/Linux ARM64 construits. Parcours HTTP réel sur une installation isolée : archives officielles 2.0 puis 2.1, redémarrage, retour à 2.0 avec activation conservée, second redémarrage, réinstallation de 2.1. Aucun contrôle visuel navigateur ni déploiement NAS effectué.

- Point de restauration persistant créé atomiquement lors d’une mise à jour de famille ; retour depuis sa carte avec aperçu et confirmation.
- Restauration des programmes et de l’écran modifiés, tout en conservant les états, réglages, autorisations, composants partagés et remplaçants choisis.
- Refus des aperçus périmés et des composants modifiés séparément ; un échec laisse tout inchangé. Un seul point est conservé par famille, consommé après retour et supprimé lors du retrait.
- Schéma SQLite 32. Les mises à jour précédant cette version ne reçoivent pas d’historique inventé. Les composants réinstallés sans version antérieure ne peuvent pas être restaurés.
- Aucun nouveau service métier extrait ni déploiement NAS. [Guide d’essai](../archive/versions/ESSAYER-LE-RETOUR-ARRIERE-049.md).

## 0.0.48 — familles dans le catalogue GitHub

Validation finale : 188 tests serveur validés, 3 essais optionnels ignorés, 33 tests web, Svelte sans erreur ni avertissement, kit et analyses Go, trois exécutables Windows/Linux amd64/Linux ARM64. Un premier essai local avait dépassé ses délais pendant des constructions concurrentes ; les deux tests concernés puis la suite complète finale ont réussi. Parcours HTTP sur serveur temporaire avec le vrai GitHub : ancienne archive 1.1 vers 2.0, mise à jour 2.1, activation et état conservés après redémarrage. Aucun test visuel navigateur ni déploiement NAS dans cette étape.

- Téléchargement vérifié des archives de familles depuis les dépôts ; contrôle des empreintes, manifestes, limites et compatibilité avant prévisualisation.
- Versions installées visibles, aperçu partagé entre catalogue et import local, retour vers la fiche de la famille après installation.
- Catalogue officiel v2 distinct pour préserver les anciens clients ; export de six exemples publics via `-export-family-repository`. Aucun accès aux données du serveur pendant cet export.
- Exemples 2.0/2.1 pour ne pas réutiliser les versions locales 1.x avec des octets différents ; estampilles Git retirées des constructions WASM distribuées.
- Pas de nouvelle migration de base, de nouveau service métier extrait ni de déploiement NAS. [Guide](../archive/versions/ESSAYER-LE-CATALOGUE-048.md).

## 0.0.47 — archives de familles installables

Validation locale : 185 tests serveur validés, 33 tests web, kit et analyses Go, Svelte sans erreur ni avertissement, trois exécutables Windows/Linux amd64/Linux ARM64. Trois essais serveur optionnels ignorés. Parcours HTTP sur serveur Windows temporaire : installation, activation, mise à jour, redémarrage, retrait et réinstallation ; outil de création d’archive exécuté et empreintes vérifiées. Vérification visuelle non terminée : connexion au compte fictif refusée par le contrôle automatique du navigateur. Aucun déploiement NAS.

- Format d’archive borné regroupant les composants exécutables existants et un écran ; import local avec aperçu statique et contrôle de l’ensemble avant validation.
- Installation et mise à jour transactionnelles, états et droits conservés, remplaçants non écrasés, réutilisation des composants partagés, refus des aperçus périmés et des versions incohérentes.
- Exemples Films/Séries/Musique 1.0 et 1.1 téléchargeables, outil de préparation d’archives pour les contributeurs, regroupement des programmes importés dans la fiche de leur famille.
- Migration schéma 31. Catalogue distant de familles, restauration globale, nouveaux médias et services encore intégrés restent à terminer. [Guide utilisateur](../archive/versions/ESSAYER-LES-FAMILLES-047.md).

## 0.0.46 — familles médias et composants avancés

Validation locale : 179 tests serveur validés (suite complète puis les six tests de regroupement après correction d’une fixture d’autorisation), 33 tests web, kit et analyses Go, Svelte sans erreur ni avertissement, trois exécutables Windows/Linux amd64/Linux ARM64. Trois essais serveur optionnels ignorés sur cette machine. Parcours HTTP avec redémarrage et parcours navigateur sur une installation temporaire. Aucun déploiement NAS.

- Manifestes de regroupement fournis pour Films, Séries et Musique : composants exclusifs/partagés, écran et version de composition.
- Préparation, désactivation et retrait des programmes déjà extraits et de leur écran dans une même transaction. Une erreur annule toute l’opération ; un aperçu périmé est refusé.
- Migration schéma 30 sans activation ni réinstallation implicite. Choix des remplaçants et droits existants conservés ; conflits vérifiés sur toutes les rubriques d’un écran alternatif.
- Cartes principales regroupées ; composants techniques fournis dans les réglages avancés et filtre du catalogue.
- Archives de familles, mises à jour coordonnées, cumul de contributions et services encore intégrés restent à terminer. [Essai et limites](../archive/versions/ESSAYER-LES-FAMILLES-046.md).

## 0.0.45 — distribution du module TMDB

Validation locale : 173 tests serveur, 33 tests interface, kit et analyses Go, Svelte sans erreur ni avertissement, trois exécutables Windows/Linux amd64/Linux ARM64. Parcours HTTP sur un vrai serveur Windows temporaire : retrait, redémarrage, activation refusée sans paquet, réinstallation puis activation. Vérifications conteneurs déléguées à GitHub Actions ; aucun déploiement NAS.

- Provisionnement unique du paquet signé de démarrage dans le stockage et le registre communs ; exécution uniquement du paquet installé, suppression du module WASI de remplacement.
- Retrait persistant et activation impossible sans paquet ; réinstallation explicite par import ou catalogue, puis activation distincte.
- Migration schéma 29 conservant versions existantes, désactivation, refus réseau et réglages. Ancien module absent et en pause laissé absent.
- Interface distinguant paquet absent, installé et en pause ; guide ESSAYER-TMDB-045.md.
- Correction d’un test d’association musicale révélé sur Linux : vérifier la date conservée de chaque fichier, sans supposer un horodatage identique entre deux fichiers.
- Adaptateur réseau/configuration et identifiants Sonarr encore dans le noyau ; aucune revendication d’indépendance complète du fournisseur.

## 0.0.44 — suppression du moteur TMDB historique

Recherche, fiches et catalogue utilisent uniquement le module. Suppression des parseurs natifs dupliqués, migration unique du choix historique, pause persistante et arrêt sans substitution après retrait ou en mode de secours. Les appels tardifs sont annulés avant enregistrement ; l’identification interrompue reste en attente. Le module fourni et les services hôtes restent à extraire complètement. [Parcours d’essai](../archive/versions/ESSAYER-TMDB-044.md).

## 0.0.43 — catalogue vidéo dans le module TMDB

TMDB 0.5.0 traite la découverte, les suggestions, les sélections d’accueil, les profils et les affiches alternatives dans son programme WASI. Contrat borné, requête de service contrôlée, réponses validées et refus de substitution silencieuse pour les anciens paquets. Paquet signé fourni au catalogue, guide utilisateur et tests de révocation. Le mode intégré historique demeure explicitement sélectionnable ; l’indépendance complète reste ouverte.

## 0.0.42 — écrans médias distribués en extensions

Quatre paquets fournissent Accueil/listes, Films, Séries et Musique. Les rangées sont déclarées dans leurs manifestes ; l’ancien Dashboard monolithique est retiré. Les pages peuvent disparaître et être remplacées par un paquet externe, avec contrôle des conflits et droits par compte. Cinéma compact est un exemple disponible dans le dépôt inclus. Provisionnement unique au schéma 27, conservation des données et accès aux réglages même sans écran actif. Services métiers et lecteurs restent à extraire.

## 0.0.41 — 29 octobre 2026

Pages et menus d’extensions via ui.pages.v1 : composition déclarative, collections et raccourcis, navigation et paramètres communs, accès par compte, retrait effectif des routes, dépôt/import et exemple Salon personnel. Les thèmes existants habillent les composants. Correction du scénario Docker 0.0.40 qui réactivait Musique avant de tester à tort la persistance des tags désactivés. [Guide et limites](../archive/versions/ESSAYER-LES-PAGES-041.md).

# 0.0.40 — Ensembles de composants médias

- Gestion groupée de Films, Séries et Musique avec aperçu détaillé et application atomique.
- Composants de fiches partagés et remplaçants conservés, refus des aperçus périmés et annulation après validation seulement.
- Checklist pondérée du découpage, estimé à environ 60 %. Les familles complètes restent à terminer.
- Correction de la validation Windows 0.0.39 : moins de sérialisation dans les grosses fiches, budget borné adapté et durée globale de test portée à vingt minutes.

## 0.0.39 — comportements des fiches par extension

Commandes, artistes, format de couverture, pistes/fichiers, rapprochement des pistes manquantes et présentation des suggestions extraits ensemble. Rendu déclaratif, permissions conservées, exemple tiers et transport borné pour grandes éditions. [Guide](../archive/versions/ESSAYER-LES-EXTENSIONS-039.md).

## 0.0.38 — En-têtes par extension

- Titres et informations du haut des fiches Films/Séries/Musique composés par un programme WASI remplaçable, avec le thème existant.
- Contrat public media.detail-header.v1 et exemple indépendant « Dans le cadre » ; import, dépôts, sélection, mise à jour et restauration communs.
- Distinction album/morceau contrôlée côté serveur ; permissions et associations vérifiées avant de transmettre les faits. Les notes portent le fournisseur réel.
- Désactivation sans perte de données ni remplacement automatique : titre simple et commandes conservés. Migration25 préservant les choix précédents.
- Affiches, liens d’artistes, commandes, suggestions et listes musicales restent intégrés ; aucun lecteur nouveau ni déploiement NAS.

## 0.0.37 — Rubriques descriptives par extension

- Informations des fiches : programme WASI indépendant pour les résumés, informations complémentaires, portraits et bandes-annonces Films/Séries.
- Contrat déclaratif media.detail-sections.v1 : blocs ordonnés, trois régions, quatre composants partagés et thémables, références contrôlées par le serveur.
- Installation, sélection explicite, désactivation, retrait, mise à jour et restauration via le moteur commun ; données conservées.
- Exemple externe « Fiche épurée », import et dépôts GitHub, migration24.
- En-têtes, commandes, suggestions, autres comportements et lecteurs restent à extraire ; aucun déploiement NAS.

## 0.0.36 — Saisons et listes d’épisodes par extension

- Nouveau module Fiches des séries installable, désactivable et remplaçable via le cycle commun ; migration23 sans changement des autres choix.
- Contrat déclaratif media.detail-list.v1, ordre/groupes/libellés fournis par le programme isolé, rendu partagé et thémable. Pas de HTML ou JavaScript externe.
- Liste simple lorsque le module manque, échoue ou dépasse ses limites. Fichiers, métadonnées et progression conservés.
- Exemple indépendant, import local et dépôts GitHub, tests de permissions, migration, remplacement, restauration et références invalides.
- Le reste des fiches et les autres comportements restent à extraire ; aucun déploiement NAS.

## 0.0.35 — Catalogues organisés par extensions

Trois programmes distincts fournissent les regroupements et le tri des films, séries et albums. Remplacement par paquet externe local ou dépôt, sélection explicite et cycle de vie partagé. Les métadonnées sont filtrées par permissions avant exécution ; aucune réécriture du catalogue. Module absent ou en panne : fichiers individuels et explication. Migration 22 sauvegardée, exemple contributeur, tests de contrats et de bibliothèque réelle. Les grandes familles médias ne sont pas encore entièrement extraites.

## 0.0.34 — 25 octobre 2026

- Lecteurs de métadonnées musicales tiers : import local, dépôts GitHub et choix explicite, sans substitution silencieuse.
- Cycle commun avec les reconnaisseurs : activation, retrait, mises à jour et restauration ; état et données conservés. Migration sauvegardée vers le schéma 21.
- Accès au seul fichier analysé affiché avant confirmation, contrat borné et refus des changements de rôle ou des accès supplémentaires.
- Exemple contributeur ID3v1 indépendant, deux versions et catalogue reproductible. Les modules média complets et leurs interfaces restent à extraire.

## 0.0.33 — 25 octobre 2026

- Lecture des informations musicales et pochettes déplacée dans un module WASI indépendant ; suppression du parseur natif du noyau.
- Nouvelle carte Informations des fichiers musicaux : activation, désactivation, désinstallation et réinstallation hors ligne. État persistant, catalogue et pochettes conservés.
- Service limité aux blocs du fichier en cours ; aucune ouverture de chemin ou connexion réseau par l’extension. Fichiers inchangés ignorés, analyse avant transaction et annulation des sessions après désactivation.
- Étape distincte de progression pour les informations musicales. Préparation temporaire des pochettes sur disque avec plafond.
- Migration du catalogue vers le schéma 20, contrats et guide contributeur. Import de lecteurs de tags tiers encore à ajouter.

## 0.0.32 — 24 octobre 2026

- Paquets de reconnaissance raccordés aux dépôts GitHub : cartes, filtre, versions installées, aperçu et installation/mise à jour via le même contrôle transactionnel que l’import local. Ouverture directe de leur fiche après installation.
- Téléchargement borné, concordance du manifeste, empreinte et politique hôte avant aperçu ; identité déclarative clairement signalée, signature du pilote TMDB inchangée. Aperçu invalidé après échec d’installation, nouvelle vérification requise.
- Catalogue contributeur reproductible avec deux versions, disponible dans les fichiers de construction et sur la branche publique `recognition-preview` du dépôt d’extensions. La branche principale reste compatible avec les anciens clients.
- Tests du cycle dépôt → installation → mise à jour → restauration hors ligne et des erreurs ; 122 tests serveur et 22 tests interface validés localement, compilations Windows/Linux/ARM64 réussies.
- Le système média complet, les contributions UI et les lecteurs restent à extraire. Aucun déploiement NAS. [Guide](../archive/versions/ESSAYER-LES-EXTENSIONS-032.md).

## 0.0.31 — 23 octobre 2026

- Enveloppe de paquet exécutable locale (schéma 2), capacités et contributions versionnées, version minimale du noyau et empreinte. Lecture statique bornée, sans extraction ; source et éditeur non authentifiés clairement signalés. Le pilote TMDB signé reste distinct et inchangé.
- Import administrateur avec prévisualisation et confirmation liée aux octets et à la révision du registre. Validation du programme dans le moteur isolé avant installation ; mise à jour et historique précédent atomiques avec le registre, restauration disponible.
- Plusieurs reconnaisseurs installables pour un média, choix explicite persistant indépendant de l’activation. Aucun remplacement automatique après retrait ou désactivation ; changement de programme annule les résultats non enregistrés. Schéma 19, sauvegarde et conservation des états antérieurs.
- Cartes des modules externes, activation, sélection, restauration et retrait ; exemple contributeur indépendant et commande de fabrication de paquet. Tests du véritable scan avec un module importé.
- Reste à faire : téléchargement de ces paquets depuis les dépôts, contributions UI, familles médias complètes et dispatch des dépendances des futurs rôles. Les reconnaisseurs acceptés actuellement n’ont ni service ni dépendance. Aucun déploiement NAS.

## 0.0.30 — 22 octobre 2026

- Modules de reconnaissance enregistrés dans le registre commun, programmes installés dans un stockage privé et installation/réinstallation hors ligne depuis les versions officielles fournies. Migration au schéma 18 avec sauvegarde ; installation initiale unique.
- Activation, désactivation et retrait persistants, annulation des scans non enregistrés et refus des résultats annulés après réactivation. Écritures du catalogue et changements d’état ordonnés ; retrait atomique du registre et du programme, sans effacement des médias et métadonnées communes.
- Trois cartes administrateur, fiches détaillées et confirmation de retrait ; réinstallation depuis la rubrique disponible, activation explicite. Mode de secours appliqué aux reconnaisseurs.
- Ce cycle porte sur la reconnaissance uniquement : paquets communautaires, choix entre implémentations, tags, écrans et autres fonctions des familles médias restent à extraire. Aucun déploiement NAS.

## 0.0.29 — 21 octobre 2026

- Reconnaissance des fichiers extraite dans trois programmes WASI : Films, Séries et Musique. Formats et règles des noms retirés du serveur ; contrat versionné commun et réponses validées.
- Un moteur interprété temporaire par scan, appels par lots de 32, sans accès aux fichiers, au réseau ni aux secrets. Le mode interprété évite la compilation native initiale trop lente sous émulation ARM64, sans augmenter les limites du serveur. Validation avant la transaction ; catalogue précédent conservé en cas d’erreur.
- Progression distincte pour la reconnaissance des noms et l’enregistrement. Tags audio et corrections existantes conservés. Construction indépendante des trois programmes sous Windows/Linux et dans Docker.
- Ces composants sont encore livrés avec le serveur, pas installables individuellement. Les écrans, tags, catalogues spécialisés et connecteurs restent à extraire. Aucun déploiement NAS.

## 0.0.28 — 20 octobre 2026

- Autorisations persistantes par extension et opération, distinctes des demandes du manifeste. Aucun nouvel accord automatique lors des mises à jour ; une opération retirée puis réintroduite nécessite un nouvel accord.
- Premier adaptateur complet : TMDB. Accès en ligne commun aux moteurs natif et Wasm, modifiable dans sa fiche par un administrateur, avec protection contre les modifications concurrentes.
- Révocation : interruption des opérations en cours et refus des résultats tardifs, même après réautorisation ; conservation des clés, fiches et images enregistrées. Les identifications interrompues restent en attente.
- Catalogue schéma 17 avec sauvegarde. TMDB conserve une fois son accès historique et reste autorisé par défaut sur une installation neuve ; les nouveaux propriétaires génériques démarrent sans accord.
- Autres adaptateurs, aperçu des nouveaux accès dans les installateurs génériques et extraction des modules média restent à raccorder. Aucun déploiement NAS.

## 0.0.27 — 19 octobre 2026

- Réglages des extensions : stockage générique par propriétaire dans SQLite, schémas enregistrés, valeurs ordinaires et secrets séparés, révisions contre les écrasements concurrents. Les secrets ne sont jamais renvoyés par l’API ; pas de chiffrement au repos ajouté.
- Routes de configuration communes réservées à l’administrateur et liées aux modules enregistrés ; compatibilité des anciennes routes conservée. Rechargement proposé après une erreur.
- Mise à jour/restauration : refus de supprimer ou reclassifier une valeur existante sans migration explicite. Le formulaire, l’archive et le registre évoluent dans une même transaction.
- Catalogue schéma 16 avec sauvegarde : déplacement de la clé TMDB dans le stockage commun. Fournisseur intégré et paquet partagent cette clé, conservée lors du retrait du seul paquet.
- Autres familles, services/permissions génériques, migrations privées, chiffrement des secrets et extraction des modules média restent en cours.

## 0.0.26 — 19 octobre 2026

- Moteur : dépendances par capacités, choix explicites entre fournisseurs, protection des consommateurs actifs et désactivation en cascade.
- Registre commun SQLite : plans de changements, révisions contre les écritures périmées, choix persistants et restauration avec états réels ; aucune sélection silencieuse d’une alternative.
- Paquet TMDB installé : archive et registre modifiés dans la même transaction lors des installations, mises à jour, restaurations et retraits ; choix de moteur durable et contrôle avant démarrage. Section Dépendances et démarrage dans sa fiche.
- Migration du catalogue au schéma 15 avec sauvegarde et reprise des paquets existants vérifiés, sans exécuter de code à la migration.
- Le pilote TMDB refuse encore les dépendances externes. Extraction des modules média, autres installateurs, réglages privés et interface générale des choix restent en cours. Lecteurs personnalisés prévus après les extensions, installation NAS neuve ensuite.

## 0.0.25 — 18 octobre 2026

- Recherche : pochettes carrées pour la musique, affiches verticales pour films et séries, type visible sous le titre.
- Distinction Album/Single/EP selon les métadonnées MusicBrainz ; repli « Sortie musicale » pour un type non renseigné. Les morceaux restent distingués des albums.
- Contrat déclaratif partagé pour les extensions : libellé libre, mots-clés, ratio, forme et cadrage de l’aperçu. Validation à la frontière du module et avant stockage, renderer commun respectant le thème, exemple Jeu/Console documenté.
- Pas de nouveau module Jeux ni de recherche globale de personnes/saisons dans cette version ; ces futurs résultats pourront réutiliser le contrat.

## 0.0.24 — 18 octobre 2026

- Interrupteur TMDB global, distinct du moteur natif ou extension ; état conservé après redémarrage et en mode secours.
- Arrêt des nouvelles recherches, suggestions, fiches, images et identifications automatiques ; annulation des opérations et rejet de leurs résultats tardifs.
- Catalogue, affiches enregistrées, corrections, clé et choix du moteur conservés ; MusicBrainz indépendant.
- Recherche et accueil actualisés après le changement, avec explication de l’état désactivé.
- Migration du catalogue vers le format 14 avec sauvegarde préalable. L’ancienne préférence de moteur ne désactive pas automatiquement le fournisseur.

# Notes historiques de développement

Ces notes décrivent les étapes précédentes. Pour compiler la version actuelle, suivre DEVELOPPEMENT.md ; pour le périmètre actuel, lire README.md. Les mentions de version, de statut de publication et de chemins ci-dessous sont historiques.

# Projet Mosaune — premier atelier

## Version 0.0.22 — cartes sans doublon

La vue « Toutes les sources » regroupe les paquets identiques des catalogues embarqué et distant. Priorité au dépôt officiel ; le filtre Source conserve chaque dépôt accessible. Identifiant, version, empreinte et métadonnées doivent correspondre pour regrouper les cartes. Aucun paquet ni donnée supprimé. Fermez le serveur puis relancez DEMARRER-WINDOWS.cmd.

## Version 0.0.21 — dépôt officiel en ligne

Le [dépôt officiel](https://github.com/car-lito/mosaune-extensions) est publié et proposé dans Réglages → Extensions → À télécharger. Cliquez sur **Charger le catalogue officiel**. Ambre et TMDB sont récupérés depuis GitHub puis vérifiés avant installation. Dernier catalogue conservé hors ligne ; actualisation volontaire, aucune installation automatique. Un dépôt officiel déjà ajouté en 0.0.20 est repris sans doublon. [Guide pas à pas](../archive/versions/ESSAYER-LE-DEPOT-OFFICIEL-021.md).

## Version 0.0.20 — catalogue d’extensions

Cartes disponibles, filtres, choix de version et installation directe depuis le catalogue. Sources GitHub publiques ajoutables, actualisation manuelle, cache conservé hors ligne et retrait sans désinstaller les paquets. Exemples intégrés disponibles sans GitHub. Le pilote exécutable reste limité aux paquets TMDB signés.

Guide : [Essayer le catalogue](../archive/versions/ESSAYER-LE-CATALOGUE-020.md). Modèle complet : [dépôt d’exemple](../../resources/packages/mosaune-repository-example.zip). Contrat auteur : [dépôts GitHub](../../extension-kit/DEPOTS-GITHUB.md). Fermer Mosaune et sauvegarder data avant de lancer DEMARRER-WINDOWS.cmd ; migration du catalogue au format 13. Le dépôt officiel est désormais publié (voir la 0.0.21 ci-dessus).

Prototype local 0.0.22 — comptes et permissions, catalogue et paquets d’extensions installables ; demandes Radarr/Sonarr, suivi des arrivées ; photos, saisons, correction des albums et lecture au survol ; accueil en rangées, recherche contextuelle, grandes fiches et profils, albums MusicBrainz, playlists avec pochettes et reprise de tous les médias. Ce n'est pas encore la bêta ni un serveur à déployer sur le NAS.

## Nouveautés et mise à jour

**0.0.19 — premier fournisseur installable :** paquets TMDB signés, aperçu de compatibilité et accès, contrôle de démarrage, installation à chaud, mise à jour conservant une version de retour et restauration. Deux paquets prêts à télécharger dans Réglages → Extensions → À télécharger : 0.4.0 puis 0.4.1. Le serveur reste en 0.0.19 pendant leur mise à jour. Base au format 12 avec sauvegarde préalable ; autres fournisseurs et clés communautaires non pris en charge à ce stade. [Guide de test](../archive/versions/ESSAYER-LES-FOURNISSEURS-019.md), [contrat et publication](../../extension-kit/PAQUETS-FOURNISSEURS.md).

**0.0.18 — réglages déclaratifs des extensions :** formulaire TMDB décrit dans un fichier, contrôles typés côté serveur, secrets conservés si laissés vides et retrait explicite. Services déclarés par le module et vérifiés à chaque invocation. Interrupteurs éteints plus contrastés ; barres de défilement masquées, défilement natif conservé. Base inchangée, clé existante réutilisée. [Guide de la 0.0.18](../archive/versions/ESSAYER-LA-018.md), [contrat pour les créateurs](../../extension-kit/configuration/README.md).

**0.0.17 — extensions en cartes :** navigation des paramètres à défilement indépendant, onglets Sur le serveur / À télécharger, recherche et grandes fiches de réglages. TMDB peut aussi produire ses fiches riches via le moteur d’extensions. Activation dans **Réglages → Extensions → TMDB**. Les modules média restent intégrés et la boutique reste à construire. [Guide pas à pas](../archive/versions/ESSAYER-LES-EXTENSIONS-017.md).

Les notes suivantes décrivent les versions précédentes.

**0.0.16 — premier branchement réel du moteur d’extensions :** la recherche TMDB peut maintenant s’exécuter dans un module séparé. Activation facultative dans **Réglages → Métadonnées → Affiches et fournisseurs** ; même clé, même catalogue, corrections conservées, retour au moteur habituel et mode de secours. Les fiches riches et images restent natives ; les paquets exécutables communautaires ne sont pas encore installables. [Guide de test](../archive/versions/ESSAYER-TMDB-EXTENSION.md), [contrat des services hôte](../../extension-kit/SERVICES-HOTE.md).

Pour reconstruire les sources, après installation des dépendances web, utiliser `scripts/build-app.ps1` : le programme TMDB est compilé en Wasm avant son inclusion dans le serveur, puis les versions Windows/Linux sont construites. Les tests du module séparé demandent aussi `extension-kit/scripts/build-lab.ps1`.

**Chantier des extensions exécutables (14 octobre) :** un [laboratoire séparé](../../extension-kit/README.md) exécute une extension de démonstration et teste ses limites, son annulation et son cycle de vie. Le lanceur **TESTER-LE-MOTEUR-EXTENSIONS.cmd** est prêt à l’emploi. Le serveur reste en 0.0.15 ; ce prototype n’installe pas encore de fournisseur dans l’application et ne touche pas au catalogue.

**0.0.15 :** refonte des thèmes : fichier déclaratif complet, palette réutilisable, polices, tailles, arrondis et états des composants. Même moteur pour Mosaune et les thèmes installés ; paramètres inclus, exceptions par rubrique facultatives. Ambre 2.0.0 et anciens paquets compatibles. Guide : [ESSAYER-LES-THEMES.md](../user/THEMES.md). Les points ci-dessous décrivent les étapes précédentes.

**0.0.14 :** Réglages → Extensions, import de paquets ZIP de thèmes avec vérification, activation/désactivation, mise à jour et désinstallation. Choix personnel et autorisations d’usage par compte, exemple Ambre clair/sombre, mode de secours. À cette étape les paramètres gardaient leur apparence native ; ils suivent le thème depuis 0.0.15. Guide : [ESSAYER-LES-EXTENSIONS.md](../archive/versions/ESSAYER-LES-EXTENSIONS.md), contrat pour les auteurs : [CREER-UNE-EXTENSION.md](../extensions/AUTHORING.md). Les modules/fournisseurs/connecteurs restent intégrés ; dépôts GitHub et extensions exécutables ne sont pas encore livrés.

**0.0.13 :** premier administrateur, comptes invités ou créés avec un mot de passe, permissions par bibliothèque, sessions révocables et données personnelles séparées. Mon compte, Utilisateurs et thèmes clair/sombre/système. Guide : [ESSAYER-LES-COMPTES.md](../archive/versions/ESSAYER-LES-COMPTES.md). Le serveur reste local à cet ordinateur.

**0.0.12 :** choix d’affiches de films/séries (propositions TMDB ou import JPEG/PNG), aperçu, retour à l’affiche automatique et stockage permanent séparé du cache. Paramètres répartis entre Bibliothèques, Métadonnées, Téléchargements et Serveur. Guide : [ESSAYER-LES-AFFICHES.md](../archive/versions/ESSAYER-LES-AFFICHES.md). Première étape du plan avant NAS ; les extensions installables restent à réaliser.

**Depuis 0.0.11 :** identification vidéo continue en arrière-plan, progression par bibliothèque, pause/reprise persistante et erreurs relançables. Le scan des fichiers a sa propre barre de progression. Les imports Radarr/Sonarr identifiés par leur chemin exact passent en priorité. Guide : [ESSAYER-LE-SCAN.md](../archive/versions/ESSAYER-LE-SCAN.md). Les fiches en attente reprennent sans rescanner les dossiers.

Depuis 0.0.10 : une liste de dossiers vide dans Téléchargements explique maintenant quoi faire. Le bouton « Ajouter un dossier de films/séries » permet de saisir le chemin accessible par Mosaune, de l’analyser et de le sélectionner directement, sans perdre les réglages en cours.

Arrêter l'ancien serveur avec **Ctrl+C**, copier le dossier **data** pour garder un point de retour, puis relancer **DEMARRER-WINDOWS.cmd** et recharger la page. Le lanceur cible `build/mosaune-0.0.19-windows-amd64.exe`. Les dossiers, progressions, playlists, comptes et configuration fournisseur existants sont conservés ; la base est mise à niveau au démarrage.

La barre de recherche est en haut ; les résultats apparaissent dans un menu contextuel. Les affiches ouvrent une grande fiche, avec suggestions en bas de page. **Ma liste**, **Favoris**, **Playlists** et **Réglages** ont leurs entrées dans le menu. Guide actuel : [ESSAYER-LES-FICHES.md](../archive/versions/ESSAYER-LES-FICHES.md). La navigation générale reste décrite dans [ESSAYER-LA-REFONTE.md](../archive/versions/ESSAYER-LA-REFONTE.md). Les demandes vidéo peuvent maintenant être envoyées à Radarr/Sonarr après configuration et confirmation. Guide : [CONFIGURER-LES-DEMANDES.md](../user/DOWNLOADS.md). Les boutons musicaux restent préparatoires.

Après une modification des fichiers sur le disque, cliquer sur **Actualiser** pour le dossier concerné. Les fichiers déjà présents n’ont pas besoin d’un nouveau scan pour reprendre leur identification. Ouvrir ensuite une carte d'album ou de série pour afficher ses pistes/épisodes. **Fiche** ouvre les informations du fichier ; la recherche comprend aussi artistes et albums. Les versions MP3 et FLAC restent deux fichiers distincts dans l'album.

Pour les affiches, résumés et acteurs, suivre [CONFIGURER-TMDB.md](../user/TMDB.md). Le fournisseur est facultatif. Les correspondances ambiguës se corrigent dans la fiche du média ; elles ne sont pas choisies automatiquement au hasard.

Le contrat Go prévu pour d'autres fournisseurs est expliqué dans [EXTENSIONS-METADONNEES.md](../extensions/PROVIDERS.md). Les paquets installables de cette version concernent uniquement les thèmes déclaratifs : les fournisseurs demandent encore du code compilé dans le serveur.

La musique dispose maintenant d’une **file d’écoute** modifiable, du mélange de la suite, des commandes précédent/suivant et de trois modes de répétition. Les **playlists** sont enregistrées sur le serveur ; la file reste propre au navigateur et se retrouve sans démarrage automatique. Guide pas à pas : [ESSAYER-LA-MUSIQUE.md](../archive/versions/ESSAYER-LA-MUSIQUE.md). Limites de cette première version : 200 pistes par liste, 100 playlists. Depuis 0.0.7, la progression musicale est conservée par fichier ; les albums identifiés peuvent être favoris. Le guide musical précédent est historique pour la disposition des écrans.

La base passe au format 11 avec la 0.0.16. Une copie SQLite cohérente `mosaune-before-extensions-…db` est créée dans data avant migration. Les anciens exécutables ne peuvent pas ouvrir ce format ; un retour à une ancienne version demande la copie du dossier data sauvegardée avant la mise à jour.

## Pour commencer sans savoir coder

1. Ouvrir le dossier du projet dans l'Explorateur Windows.
2. Double-cliquer sur **DEMARRER-WINDOWS.cmd**. Une fenêtre reste ouverte pendant le fonctionnement du serveur.
3. Ouvrir **http://127.0.0.1:47831** dans Edge ou Chrome si le navigateur ne s'ouvre pas automatiquement.
4. Au premier lancement, créer l’administrateur avec le code affiché dans la fenêtre du serveur. Puis dans **Réglages → Bibliothèques**, cliquer sur **Ajouter un dossier**. Commencer avec un petit dossier d'essai, contenant quelques morceaux ou vidéos.
5. Dans l'Explorateur Windows, ouvrir ce dossier puis faire **Ctrl+L**, **Ctrl+C** pour copier son adresse. Coller cette adresse dans **Chemin complet du dossier**.
6. Choisir **Musique**, **Films** ou **Séries**, donner éventuellement un nom, puis cliquer sur **Ajouter et analyser**. Les sous-dossiers sont aussi parcourus. Prévoir un dossier distinct par type de média.
7. Ouvrir la carte d'un album, film ou série, puis cliquer sur **Lire** ou sur le bouton ▶ d’une piste/un épisode. Le titre d’un morceau ouvre sa fiche. La musique continue lors de la navigation. Recharger la page : les fichiers du dossier doivent toujours être là.
8. Lire une vidéo compatible, avancer, mettre en pause puis fermer le lecteur. Après rechargement, la rangée **Reprendre le fil** permet de poursuivre. Son menu ••• propose de marquer le média vu/écouté ou non lu, avec position remise à zéro.
9. Après avoir ajouté ou retiré vous-même un fichier dans le dossier, cliquer sur **Actualiser** à côté de ce dossier. Mosaune actualise son catalogue sans supprimer de fichier sur le disque.

Pour arrêter le serveur lancé par ce script, revenir dans sa fenêtre et appuyer sur **Ctrl+C**.

Vérifier **v0.0.19** en bas de la barre latérale sur une grande fenêtre. Les anciens exécutables sont conservés. Le chantier du lecteur et des pistes est reporté ; son découpage est expliqué dans [LECTEUR-A-VENIR.md](../archive/PLAYER-EARLY-DESIGN.md).

Le mode **Choisir des fichiers** reste disponible pour un essai ponctuel : ses entrées disparaissent au rechargement et leur progression n'est pas conservée. Les dossiers ajoutés dans **Vos dossiers**, eux, sont mémorisés par le serveur. Dans les deux cas, les originaux ne sont jamais modifiés.

## Ce qui fonctionne dans ce prototype

- Accueil et navigation Films / Séries / Musique, interface adaptée aux petites fenêtres.
- Serveur Go qui fournit l'interface et annonce les modules actifs.
- Catalogue SQLite conservé dans `data/mosaune.db` avec le lanceur Windows.
- Ajout de dossiers par type, analyse récursive des extensions reconnues, rafraîchissement manuel.
- Recherche dans le catalogue et les fichiers temporaires ; lecture depuis le serveur avec déplacement dans le média.
- Progression films/séries/musique enregistrée toutes les cinq secondes pendant la lecture, à la pause, au déplacement et à la fermeture du lecteur. Reprise sur lecture explicite ; commandes vu/écouté et non lu. Fin naturelle marquée terminée.
- Si le dossier est inaccessible ou l'analyse échoue, le catalogue précédent reste intact. Les fichiers absents après une analyse réussie sont masqués ; une modification de taille/date réinitialise la progression.
- Lecture persistante pendant la navigation interne, passage au fichier suivant du même album ou de la même série ; les fichiers temporaires gardent leur file par type.
- Tags musicaux et pochettes intégrées ; classement par album et artiste d'album, titres et numéros de pistes disponibles.
- Séries regroupées, saisons et épisodes issus des noms usuels S01E02 ou 1x02. Présentation en cartes et fiches détaillées.
- Fournisseur TMDB facultatif, mise en cache locale des textes/images, identification prudente et correction manuelle de correspondance.
- Demandes Radarr/Sonarr avec configuration guidée, confirmation, déduplication, suivi persistant, contrôle de disponibilité locale et notification dans l’interface.
- Démarrage possible avec vidéo seulement ou musique seulement.

Les deux modules sont encore des capacités intégrées au prototype, activables au démarrage. Ce n'est pas le futur mécanisme de plugins installables, ni une preuve de son isolation. L'apparence est une première proposition modifiable.

## Ce qui viendra ensuite

Installation NAS, recommandations personnalisées, connecteur musical, abonnements, webhooks d’import, comptes, apps Android et TV, hors-ligne mobile et extensions installables. Les commandes audio/vidéo de base restent celles du navigateur ; les commandes de file et de répétition sont fournies par Mosaune.

Cette première analyse est manuelle, parcourt tout le dossier et doit se terminer avant de fermer la page. Les arrivées liées aux demandes bénéficient désormais d’une analyse périodique des dossiers associés ; pas encore de surveillance générale du disque ni de tâche de scan reprenable, de correction des dossiers sources ni de pagination des grands catalogues. Les liens symboliques sont ignorés. Les noms viennent des fichiers, de leurs tags ou du fournisseur sélectionné. La progression est unique pour cette installation, sans comptes ni résolution des conflits entre onglets/appareils. Une fermeture brutale peut perdre les dernières secondes non envoyées. Les épisodes multiples gardent pour l'instant leur identification locale ; la correction d'une correspondance porte sur un fichier à la fois.

Ne pas placer la base SQLite sur un partage réseau. Pour sauvegarder le catalogue, arrêter Mosaune puis copier **tout le dossier data** ; les médias restent à sauvegarder séparément. En dehors du lanceur, l'option `-data-dir` choisit ce dossier. Sans option, il est créé à côté de l'exécutable. Les quatre médias fournis ont été utilisés en lecture seule avec un catalogue de test séparé. Aucun accès au NAS effectué.

Le serveur écoute uniquement sur **127.0.0.1**, une adresse accessible depuis cet ordinateur. Il n'a pas encore d'authentification et ne doit pas être publié sur Internet. Il peut lire un partage NAS si l’utilisateur l’ajoute explicitement dans ses dossiers. Aucun accès au NAS personnel n’a été effectué pendant le développement.

## La notion du jour

La **base de données** est le carnet de Mosaune : elle retient où se trouvent les médias et où vous en êtes dans une vidéo. SQLite range ce carnet dans un fichier, sans service supplémentaire à installer. Vos films restent dans leurs dossiers. Node et les outils de développement ne sont pas nécessaires pour lancer l'exécutable Go.

## Retours utiles pour la prochaine étape

- L'organisation Films / Séries / Musique est-elle claire ?
- Le style visuel te plaît-il, et le texte est-il suffisamment lisible ?
- La musique continue-t-elle quand tu changes d'espace ?
- Quel type de fichier fonctionne ou échoue, et dans quel navigateur ? Inutile d'envoyer le média lui-même.

## Pour reconstruire le projet plus tard

Prérequis : Node 24+, npm, et Go 1.26 ou supérieur. Versions exactes utilisées et résultats dans **VALIDATION.md**. Dépendances verrouillées dans `package-lock.json`, `go.mod` et `go.sum`. Le pilote [SQLite en Go](https://pkg.go.dev/modernc.org/sqlite) permet la construction avec `CGO_ENABLED=0`.

Depuis le dossier du projet, sous Windows ou Linux :

```sh
npm ci --ignore-scripts
npm run check
node --test web/src/progress.test.mjs web/src/collection.test.mjs web/src/music.test.mjs
npm run build
go test ./...
```

Sous Windows :

```powershell
New-Item -ItemType Directory -Force build
go build -trimpath -o build/mosaune-0.0.16-windows-amd64.exe .
./build/mosaune-0.0.16-windows-amd64.exe -data-dir ./data
```

Sous Linux x86-64 :

```sh
mkdir -p build
go build -trimpath -o build/mosaune-linux-amd64 .
./build/mosaune-linux-amd64 -data-dir ./data
```

Exemple pour n'activer que la musique : ajouter `-modules music` à la commande de démarrage. `-modules video` active films/séries. `-port 47832` change le port local. Ces options ne rendent pas le serveur accessible sur le réseau.

Les exécutables ARM64 et x86-64 produits sur Windows sont des vérifications de compilation. Ils ne prouvent pas encore un fonctionnement validé sur le Pi ou Omarchy. Aucun environnement de développement n'est installé globalement par cet atelier : les outils temporaires résident dans le dossier `work` voisin.

## Reprendre sur un autre poste

Conserver les sources, les guides et les fichiers de verrouillage. Les dossiers `node_modules`, `web/dist` et `build` se reconstruisent et sont exclus de Git. `data` contient l'état personnel, également exclu de Git ; ne pas le supprimer en pensant qu'il se reconstruit. Les chemins Windows du catalogue ne fonctionneront pas tels quels sous Linux : la migration des sources reste à préparer. Le dépôt distant n'est pas encore créé. La feuille de route maîtresse reste dans `outputs/ROADMAP-MEDIA.md`.

Avant une publication, choisir la licence du projet et ajouter les notices des dépendances. Aucun dépôt n'a été publié pendant cet atelier.
