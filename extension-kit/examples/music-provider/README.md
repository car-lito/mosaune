# Fournisseur musical de démonstration (E3, lot 2c)

Source **fictive**, sans service réel. Elle prouve qu’un fournisseur musical inconnu du serveur s’installe et fonctionne depuis son seul paquet signé, par l’adaptateur générique, sans code propre à lui dans le serveur.

- `manifest.json` : fournisseur `musique-exemple` (type `music`), profil `metadata.v1`, `minCore` 0.0.120 (présentation des éditions) ([PROVIDERS](../../../docs/extensions/PROVIDERS.md)). Il déclare :
  - les opérations `match`, `link`, `profile` et `artists` ; `search` et `release` sont toujours servies ;
  - une recherche avec éditions similaires, la rangée `a-venir` choisie par artiste (`contributors`) et la rangée `nouveautes` choisie par type (depuis 0.0.118) ;
  - le parcours d’images (`visuals`) ;
  - trois sources `.invalid` : le catalogue JSON, les pochettes (avec un miroir de redirection déclaré) et les portraits.
- `source/` : le module WASI. Il répond à `metadata.music-catalog.v1` et aux étapes de `metadata.visual.v1`. Il lit le catalogue fictif seulement par le service hôte `metadata.http.v1`, reconnaît ses propres liens d’édition, et fournit les crédits des portraits. Il n’a ni réseau, ni fichiers, ni clé.

`node scripts/project.mjs check` compile `module-1.0.0.wasm` et `module-1.1.0.wasm`, qui ne sont pas suivis par Git. Les tests serveur (`provider_generic_music_test.go`) signent ce paquet avec une clé de test et servent la source fictive localement.
