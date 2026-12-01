# Fournisseur de démonstration (E3)

Source **fictive**, sans service réel. Elle prouve qu’un fournisseur inconnu du serveur s’installe et fonctionne depuis son seul paquet signé, sans code propre à lui dans le serveur.

- `manifest.json` : manifeste du paquet (profil `metadata.v1`, voir [PROVIDERS](../../../docs/extensions/PROVIDERS.md)). Il déclare le fournisseur `exemple` (films), un jeton secret, une langue, et deux sources fictives : `catalogue.exemple.invalid` (JSON) et `images.exemple.invalid` (images). Le domaine `.invalid` ne peut jamais atteindre un vrai service.
- `source/` : le module WASI. Il répond au test de démarrage, à la recherche (`metadata.search.v1`) et aux fiches (`metadata.video-details.v1`). Il lit le catalogue fictif uniquement par le service hôte `metadata.http.v1` ; il n’a ni réseau, ni fichiers, ni clé.
- **0.0.103 (lot 1) :** installation, mise à jour, restauration et retrait par l’installateur générique.
- **0.0.105 (lot 2) :** recherche, fiche, images, réglages et accès en ligne par l’adaptateur générique. Les tests serveur signent ce paquet avec une clé de test et servent la source fictive localement.

Deux versions sont compilées par `node scripts/project.mjs check` (`module-1.0.0.wasm`, `module-1.1.0.wasm`, non suivis par Git) :

```powershell
$env:GOOS = 'wasip1'; $env:GOARCH = 'wasm'
go build -trimpath -ldflags='-s -w -X main.buildVersion=1.0.0' -o examples/provider/module-1.0.0.wasm ./examples/provider/source
Remove-Item Env:GOOS, Env:GOARCH
```

La clé officielle reste la seule clé reconnue par défaut. Ajouter un dépôt GitHub ne donne aucune confiance : signé d’une autre clé, ce paquet de démonstration est refusé par un serveur réel. L’ajout de clés communautaires par l’administrateur sera conçu plus tard.
