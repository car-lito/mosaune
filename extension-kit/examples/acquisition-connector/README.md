# Composant de demandes d’exemple (E3, lot 4c)

Cet exemple montre qu’un composant de demandes peut apporter un **nouveau connecteur** sans modifier le serveur ni `acquisitionconfig`. Il remplace en bloc le composant fourni et déclare un seul connecteur Films, `cinedemo` (« Cinémathèque de démonstration »). Ce service est **fictif** : seuls les tests le servent, sur l’adresse locale `127.0.0.1`.

## Contenu

- `extension.json` : manifeste du paquet (`acquisition.plan.v1`, contribution `video`, cœur minimal 0.0.137). Avant 0.0.137, le suivi d’un connecteur déclaré était refusé : un cœur plus ancien refuse donc ce paquet à l’import.
- `source/connectors.json` : déclaration du connecteur (identifiant, libellé, type Films, modèle `film`, identifiants `tmdb`, nom de service attendu).
- `source/settings.json` : formulaire affiché dans Réglages → Téléchargements.
- `source/transport.json` et `source/wire.json` : routes et noms JSON propres au service (`api/demo/etat`, `oeuvres`, `file`, `numero`, `qualite`, `suivi`…). Ils diffèrent volontairement de ceux de Radarr.
- `source/main.go` : plan d’envoi, programme d’envoi et états de suivi d’un film, validés par le contrat [acquisition/v1](../../capabilities/acquisition/v1/README.md).

Le composant reçoit seulement des données bornées : ni adresse, ni clé, ni chemin privé. L’hôte garde l’adresse saisie par l’administrateur, la clé, l’en-tête `X-Api-Key`, les délais, les tailles et le refus des redirections.

## Construction et signature

`node scripts/project.mjs check` compile `module.wasm` (non suivi par Git). Manuellement, depuis `extension-kit` :

```powershell
$env:GOOS = 'wasip1'; $env:GOARCH = 'wasm'
go build -trimpath -ldflags='-s -w' -o examples/acquisition-connector/module.wasm ./examples/acquisition-connector/source
Remove-Item Env:GOOS, Env:GOARCH
```

Un connecteur autre que Radarr et Sonarr exige un composant signé par une clé reconnue. La clé officielle reste la seule clé reconnue par défaut : ce paquet n’est donc pas installable sur un serveur réel. Les tests serveur le signent avec une clé de test générée à chaque exécution. Sans signature, il est refusé à l’import.

## Parcours vérifié

`server/acquisition_example_test.go` vérifie d’abord que le paquet signé est refusé par un cœur 0.0.136 et accepté à partir de 0.0.137. Il installe ensuite ce paquet et le choisit, puis :

1. vérifie le formulaire et le libellé déclarés ;
2. teste la connexion, enregistre les réglages et refuse une mauvaise clé ;
3. prépare l’aperçu, confirme la demande et contrôle l’envoi dans le dialecte du service ;
4. suit la demande : téléchargement avec progression, puis import par le service ;
5. revient au composant fourni : la demande passe en pause, le service n’est plus contacté et ses réglages sont conservés.

Radarr reste configuré pendant tout le parcours, sans être contacté ni modifié. Le test vérifie aussi que ni le serveur ni `acquisitionconfig` ne contiennent le nom `cinedemo`.
