# Contribuer ou reprendre le développement

Lire d’abord [AGENTS](../../AGENTS.md), [STATUS](../STATUS.md), [DECISIONS](../product/DECISIONS.md) et [ROADMAP](../ROADMAP.md). Ce parcours vaut pour un humain comme pour une IA découvrant le dépôt.

## Choisir et livrer un lot

1. Vérifier l’état Git et le dernier résultat de CI. Prendre un objectif cohérent dans la roadmap ; ne pas recréer un mécanisme déjà décrit comme livré.
2. Repérer contrats, implémentations, migrations et tests concernés. Distinguer primitive hôte et règle métier avant d’ajouter du code au serveur.
3. Écrire une proposition concrète si le lot modifie un choix produit, un format de stockage ou une frontière de confiance. Pour les corrections ordinaires, conserver les conventions établies.
4. Implémenter et tester les comportements utiles, y compris absence/désactivation du composant, permissions et réponse périmée lorsque concernés. Ne pas modifier une base personnelle pour obtenir une démonstration.
5. Mettre à jour documentation et historique, vérifier liens et arborescence. Décrire résultat, tests et limites dans la proposition de modification.

## Conventions

- [Arborescence obligatoire](../architecture/OVERVIEW.md). Tests adjacents, données de test synthétiques, aucun fichier « essai-version » supplémentaire à la racine.
- Contrats versionnés : bornes explicites, validation des réponses, compatibilité et migration documentées. Respecter les états attendus avant une écriture.
- Une désactivation doit arrêter les appels concernés et empêcher leurs résultats tardifs d’être publiés. Une réactivation ne valide pas un ancien appel.
- L’UI et les providers utilisent des capacités déclarées et validées, pas une reconnaissance de nom. Un fournisseur ne choisit pas librement sa clé de confiance ou ses permissions réseau.
- Les fichiers dans `resources/packages/` sont signés : ne pas les modifier ni les recomprimer pour « nettoyer ». Les anciens paquets et migrations nécessaires restent conservés.
- Versions du serveur (`server/main.go`) et du produit (`package.json`, verrou npm) cohérentes. La version d’un composant ou paquet évolue selon son propre contrat, pas à chaque version du serveur.
- Français dans les explications produit ; conserver les conventions de code existantes. Ne pas ajouter de jargon technique dans les parcours utilisateur.

## Contrats HTTP, secrets et formulaires

Ces règles sont communes à toutes les extensions. Elles proviennent des revues des versions 0.0.86–90 ; ce sont des invariants à préserver, pas une liste de défauts encore ouverts ni des consignes propres à un modèle d’IA.

### Séparer réponse, affichage et requête

Un objet reçu du serveur n’est pas nécessairement un corps de requête valide. Les propriétés de présentation (`kind`, titres, schéma, erreurs, état calculé…) ne doivent pas repartir automatiquement par une décomposition avec reste ou une copie de l’objet entier. Définir les champs d’écriture autorisés et construire explicitement le corps envoyé, y compris les révisions exigées. Le serveur conserve la décision sur le type de média, les permissions et les propriétaires de données.

Exemple : l’ajout de `kind` à la réponse des réglages Téléchargements a cassé test et enregistrement, car le formulaire le renvoyait vers des routes qui le refusaient. Corriger le constructeur de requête, pas le décodeur strict : ne pas retirer `DisallowUnknownFields` pour faire passer une réponse recyclée.

Lorsqu’un contrat change, vérifier les deux côtés. Un test de régression doit utiliser le sérialiseur réellement appelé par l’UI et confronter son résultat au contrat de la route concernée (test d’intégration, ou fixture partagée vérifiée côté client et serveur). Un corps HTTP recréé à la main dans un test Go peut oublier précisément le champ parasite envoyé par le navigateur. Vérifier seulement les libellés ou l’absence d’un nom dans le source ne couvre pas ce risque.

### Respecter le schéma des secrets jusqu’à l’écriture

Le noyau ne doit pas rogner ou transformer systématiquement une valeur secrète. Tester si elle est vide ou uniquement composée d’espaces peut utiliser une copie normalisée ; conserver l’original pour le schéma. Un champ au format `token` peut déclarer une normalisation, un secret opaque peut rendre les espaces significatifs. Une valeur vide n’efface pas silencieusement la valeur existante : utiliser l’opération explicite prévue (`DELETE`, `clearSecrets`, confirmation de retrait).

Valider puis écrire dans le même champ déclaré via la liaison de configuration du fournisseur. Ne pas valider un champ puis laisser un autre adaptateur choisir une destination différente. Vérifier paquet et révision lors de l’écriture ; un schéma devenu indisponible ou périmé doit provoquer un refus, sans repli caché ni écriture partielle. Couvrir une source différente de TMDB, secret opaque avec espaces, token normalisé, refus du vide, retrait explicite et changement de paquet. Les réponses et erreurs ne doivent pas exposer la valeur.

### Traiter un formulaire comme un état vivant

Une installation, mise à jour, restauration ou modification dans une autre vue peut changer son schéma, ses valeurs ou ses autorisations. Le formulaire suit son propriétaire et sa révision ; les anciennes réponses ne doivent pas remplir le nouveau formulaire, même en cas d’erreur ou de démontage.

Un rafraîchissement automatique peut commencer avant une saisie et revenir après : vérifier les modifications non enregistrées aussi **après l’attente réseau**, avant d’appliquer la réponse. Conserver les saisies et avertir si elles seraient écrasées. Inclure les contrôles d’autorisations dans cette réflexion. Un rechargement explicitement demandé peut remplacer les saisies après information de l’utilisateur ; le distinguer du rechargement automatique.

Tester l’ordre des événements avec des réponses différées contrôlables : requête partie, saisie, réponse reçue ; puis changement de propriétaire et réponse ancienne. Les tests d’une petite fonction de décision sont utiles, mais ne démontrent pas seuls que le composant l’appelle au bon moment. Un essai ciblé du composant ou un test UI adapté complète cette preuve ; signaler ce qui n’a pas été essayé, sans multiplier les vérifications manuelles inutiles.

## Vérification avant envoi

`node scripts/project.mjs check` reconstruit les ressources puis exécute Svelte, Node, tests Go et vet des deux modules. `build` construit les trois cibles ; `ci` combine les deux. `node scripts/test-minimal.mjs` vérifie le parcours depuis un catalogue temporaire vide. `node scripts/check-repository.mjs` contrôle les liens locaux, les fichiers racine et les chemins interdits à la publication.

Pour une modification étroite, des tests ciblés suffisent pendant le développement ; la CI complète reste la référence avant fusion. Pour une réorganisation, faire une construction depuis une copie propre des fichiers suivis : les anciennes sorties locales peuvent masquer un oubli de chemin.

Une suite ayant échoué puis un test isolé réussi n’équivalent pas à une suite complète relancée avec succès : donner ces résultats séparément. Consulter la CI du commit exact publié ; celle de la version précédente ne suffit pas. Si les fichiers changent pendant une revue, figer une copie de lecture ou coordonner les interventions avant de conclure ; ne pas restaurer le travail d’un autre contributeur pour faciliter ses propres tests.

## Publication et données privées

Le propriétaire autorise les publications de préversions sur son dépôt ; cela n’implique aucun déploiement sur son NAS. La CI peut publier une image GHCR après validation. Ne jamais ajouter credentials, médias, bases SQLite, clés privées, fichiers `.env` réels ou rapports issus d’un catalogue personnel.

Un rapport de problème doit contenir version, plateforme, étapes et erreur expurgée. La licence globale reste à décider : le dépôt public seul ne vaut pas autorisation open source. Les contributions et dépendances doivent conserver leurs notices.
