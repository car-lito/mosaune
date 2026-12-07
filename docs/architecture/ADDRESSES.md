# Adresses du navigateur — contrat v1

Depuis la 0.0.129, chaque écran de Mosaune a sa propre adresse. Recharger la page, coller un lien dans un nouvel onglet ou se connecter après avoir ouvert un lien ramène au même écran. Retour et Avancer suivent la navigation.

Le contrat est écrit dans `web/src/routes.ts` (`ADDRESS_VERSION = 1`) et testé dans `web/src/routes.test.mjs`. Une adresse publiée ne change pas de sens dans une version ultérieure ; une nouvelle forme s’ajoute à côté.

## Formes reconnues

| Écran | Adresse |
|---|---|
| Accueil | `/` |
| Films, Séries, Musique | `/films`, `/series`, `/musique` |
| Ma liste, Favoris, Playlists, Demandes | `/ma-liste`, `/favoris`, `/playlists`, `/demandes` |
| Fiche d’un groupe local (film, série, album) | `/fiche/<id de média>` : le groupe qui contient ce fichier |
| Fiche d’un seul fichier (par exemple un morceau) | `/element/<id de média>` |
| Fiche d’une œuvre (liste, favoris, découverte) | `/oeuvre/<id d’œuvre>` |
| Personne d’un fournisseur | `/personne/<fournisseur>/<id>` |
| Artiste local, sans identifiant | `/artiste?nom=<nom de l’artiste>` |
| Page d’extension | `/pages/<extension>/<page>` |
| Rubriques des réglages | `/reglages/compte`, `utilisateurs`, `bibliotheques`, `metadonnees`, `telechargements`, `serveur`, `extensions` (`/reglages` mène à `compte`) |
| Réglages fournis par une extension | `/reglages/pages/<extension>/<page>` |
| Extensions : catalogue à télécharger | `/reglages/extensions/a-telecharger` |
| Extensions : une carte | `/reglages/extensions/fournisseurs/<id>`, `familles/<id>`, `composants/<id>`, `informations-musicales`, `paquets/<id>` |

## Règles

- **Pas de donnée privée dans l’adresse.** Seuls des identifiants déjà donnés par l’API : identifiants aléatoires des médias, empreintes des œuvres, identifiants publics des fournisseurs et paquets. Jamais de chemin de fichier, clé, nom de compte ou titre du catalogue. Exception provisoire : le nom d’un artiste local sans identifiant, lu dans les tags, en paramètre `nom` (voir la limite connue).
- **Contrôle à l’ouverture.** Une adresse est relue sans confiance : identifiants limités à des caractères sûrs, sans `/`. La fiche est reconstruite depuis le catalogue du compte connecté. Si elle n’existe pas ou n’est pas accessible, l’écran indique « Fiche introuvable ». Une forme inconnue indique « Adresse inconnue ». Une rubrique ou une carte d’extension non accessible au compte renvoie à la liste avec un message.
- **Historique.** Chaque navigation de l’utilisateur ajoute une entrée. Les corrections faites par Mosaune (forme canonique, carte disparue, actualisation du catalogue) remplacent l’entrée courante. Les filtres, recherches et panneaux temporaires ne créent pas d’entrée. Toute nouvelle navigation de l’utilisateur annule l’ouverture d’une adresse encore en cours : sa réponse tardive, réussie ou en échec, ne remplace jamais le dernier choix (#22). La flèche ← de l’en-tête revient en arrière dans l’historique quand l’entrée précédente vient de Mosaune, sinon vers la rubrique de la fiche.
- **Serveur.** `server/app_shell.go` renvoie `index.html` pour ces chemins, en HTTP local comme en HTTPS direct. Les routes `/api/` gardent leurs réponses (401, 404), et un fichier statique absent (`/assets/…`, `/favicon.ico`) reste un 404. Les fichiers restent embarqués par `resources/embedded.go` (`all:web/dist`). Docker n’a pas de configuration propre aux adresses.

## Liens ouverts depuis un autre site

Depuis la 0.0.130, un lien suivi depuis un autre site (messagerie web, par exemple) ouvre la page demandée. Le contrôle d’origine (`server/network.go`, `pageNavigation`) fait une seule exception, décidée par le propriétaire :

- requête `GET` avec `Sec-Fetch-Mode: navigate` et `Sec-Fetch-Dest: document` ;
- chemin auquel l’application répond par sa page (`appShellPage`, route `GET /` du serveur) : jamais une route `/api/`, un flux média, un fichier statique ou `/healthz`.

Tout le reste garde le refus : appels `fetch`, scripts, iframes (aussi bloquées par `frame-ancestors 'none'`), `HEAD`, toute écriture, mauvais hôte, HTTP au lieu de HTTPS, en-tête `Origin` étranger. La page reçue ne contient aucune donnée : l’interface charge ensuite ses données par des requêtes de même origine, avec la session habituelle. Tests : `server/app_shell_test.go`.

## Limite connue

Le nom d’un artiste local sans identifiant reste lisible dans `/artiste?nom=` : il apparaît dans l’historique et dans les liens copiés (`Referrer-Policy: no-referrer` évite seulement son envoi comme référent). Un identifiant stable pour les artistes locaux est préférable à terme, en gardant l’ouverture des liens v1 déjà publiés.
