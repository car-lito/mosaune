# Fournisseur de démonstration (E3)

Source **fictive**, sans service réel. Elle prouve qu’un fournisseur inconnu du serveur s’installe et fonctionne depuis son seul paquet signé, sans code propre à lui dans le serveur.

- `manifest.json` : manifeste du paquet (profil `metadata.v1`, voir [PROVIDERS](../../../docs/extensions/PROVIDERS.md)). Il déclare le fournisseur `exemple` (films), un jeton secret, une langue, et trois sources fictives : `catalogue.exemple.invalid` (JSON), `images.exemple.invalid` et `vignettes.exemple.invalid` (images). Le domaine `.invalid` ne peut jamais atteindre un vrai service. Depuis 0.0.108, il déclare aussi une découverte avec œuvres similaires, une rangée `a-l-affiche`, les personnes et les affiches, une route d’identifiant `imdb` et des liens vidéo fictifs.
- `source/` : le module WASI. Il répond au test de démarrage, à la recherche (`metadata.search.v1`), aux fiches (`metadata.video-details.v1`) et au catalogue déclaré (`metadata.video-catalog.v1`). Il lit le catalogue fictif uniquement par le service hôte `metadata.http.v1` ; il n’a ni réseau, ni fichiers, ni clé.
- **0.0.103 (lot 1) :** installation, mise à jour, restauration et retrait par l’installateur générique.
- **0.0.105 (lot 2a) :** recherche, fiche, images, réglages et accès en ligne par l’adaptateur générique. Les tests serveur signent ce paquet avec une clé de test et servent la source fictive localement.
- **0.0.108 (lot 2b) :** fonctions déclarées (découverte, rangée, personnes, affiches, identifiants, bandes-annonces).
- **0.0.115–0.0.116 (lot 2c) :** le module répond aussi aux étapes du parcours d’images (`metadata.visual.v1`, références `visual:portrait/…`). Le manifeste publié ne le déclare pas ; les tests ajoutent la déclaration, ou un miroir de redirection, à une copie signée d’une clé de test. Le module lit une enveloppe de 1 Mio pour recevoir une réponse JSON du parcours.

Trois modules sont compilés par `node scripts/project.mjs check` (`module-1.0.0.wasm`, `module-1.1.0.wasm`, et `module-autre.wasm`, qui annonce l’identité `autre` pour les tests de collision ; non suivis par Git) :

```powershell
$env:GOOS = 'wasip1'; $env:GOARCH = 'wasm'
go build -trimpath -ldflags='-s -w -X main.buildVersion=1.0.0' -o examples/provider/module-1.0.0.wasm ./examples/provider/source
Remove-Item Env:GOOS, Env:GOARCH
```

La clé officielle reste la seule clé reconnue par défaut. Ajouter un dépôt GitHub ne donne aucune confiance : signé d’une autre clé, ce paquet de démonstration est refusé par un serveur réel. L’ajout de clés communautaires par l’administrateur sera conçu plus tard.
