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

- **Pas de donnée privée dans l’adresse.** Seuls des identifiants déjà donnés par l’API : identifiants aléatoires des médias, empreintes des œuvres, identifiants publics des fournisseurs et paquets. Jamais de chemin de fichier, clé, nom de compte ou titre du catalogue. Exception assumée : le nom d’un artiste local sans identifiant, lu dans les tags, en paramètre `nom`.
- **Contrôle à l’ouverture.** Une adresse est relue sans confiance : identifiants limités à des caractères sûrs, sans `/`. La fiche est reconstruite depuis le catalogue du compte connecté. Si elle n’existe pas ou n’est pas accessible, l’écran indique « Fiche introuvable ». Une forme inconnue indique « Adresse inconnue ». Une rubrique ou une carte d’extension non accessible au compte renvoie à la liste avec un message.
- **Historique.** Chaque navigation de l’utilisateur ajoute une entrée. Les corrections faites par Mosaune (forme canonique, carte disparue, actualisation du catalogue) remplacent l’entrée courante. Les filtres, recherches et panneaux temporaires ne créent pas d’entrée. La flèche ← de l’en-tête revient en arrière dans l’historique quand l’entrée précédente vient de Mosaune, sinon vers la rubrique de la fiche.
- **Serveur.** `server/app_shell.go` renvoie `index.html` pour ces chemins, en HTTP local comme en HTTPS direct. Les routes `/api/` gardent leurs réponses (401, 404), et un fichier statique absent (`/assets/…`, `/favicon.ico`) reste un 404. Les fichiers restent embarqués par `resources/embedded.go` (`all:web/dist`). Docker n’a pas de configuration propre aux adresses.

## Limite connue

Un lien ouvert depuis un autre site (messagerie web, par exemple) arrive avec `Sec-Fetch-Site: cross-site`. Le contrôle d’origine existant (`server/network.go`) le refuse, comme avant pour `/`. Coller l’adresse dans la barre ou l’ouvrir depuis un favori fonctionne. Assouplir ce contrôle pour les seules navigations de page relève d’une décision de sécurité du propriétaire.
