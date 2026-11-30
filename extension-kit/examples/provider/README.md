# Fournisseur de démonstration (E3)

Source **fictive** et locale, sans service réel, sans réseau ni accès aux fichiers. Elle sert à prouver qu’un second fournisseur s’installe par le parcours normal des paquets, sans code propre à lui dans le serveur.

- **0.0.103 (lot 1) :** le module répond seulement au test de démarrage (`system.health.v1`) avec sa version et son identité `exemple`. Les tests serveur le signent avec une clé de test, puis l’installent, le mettent à jour, le restaurent et le retirent par les routes `/api/v1/provider-packages/exemple/…`.
- **Lot 2 (à venir) :** recherche et fiches via l’adaptateur générique de l’hôte, depuis une source fictive servie localement.

Deux versions sont compilées par `node scripts/project.mjs check` (`module-1.0.0.wasm`, `module-1.1.0.wasm`, non suivis par Git) :

```powershell
$env:GOOS = 'wasip1'; $env:GOARCH = 'wasm'
go build -trimpath -ldflags='-s -w -X main.buildVersion=1.0.0' -o examples/provider/module-1.0.0.wasm ./examples/provider/source
Remove-Item Env:GOOS, Env:GOARCH
```

La clé officielle reste la seule clé reconnue par défaut. Ajouter un dépôt GitHub ne donne aucune confiance.
