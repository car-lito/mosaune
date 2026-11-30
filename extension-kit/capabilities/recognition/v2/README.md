# Reconnaissance locale v2

Capacité `media.recognition.v2` (Mosaune 0.0.101). Mêmes opérations, lots, limites et formats que la [v1](../v1/README.md). La v2 ajoute **les décisions de la famille sur l’œuvre** à laquelle appartient chaque fichier. Le serveur les applique sans nommer de type de média.

## Réponse `recognize`

Pour un fichier accepté, deux champs sont **obligatoires** :

```json
{"accepted":true,"title":"Titre","series":"Show","season":1,"episode":2,
 "work":{"title":"Show","part":true},"identification":"automatic"}
```

- `work.title` : titre à chercher pour identifier l’œuvre. Obligatoire avec `automatic`, facultatif sinon. Pas de texte vide ou d’espaces seuls, pas de retour à la ligne ni d’octet nul, 4096 octets au plus.
- `work.part` : le fichier est **une partie** de l’œuvre, par exemple l’épisode d’une série. La fiche de l’œuvre prend alors le titre du conteneur donné par le fournisseur (champ commun `series`), ou à défaut `work.title`. Elle ne reprend jamais le résumé, les personnes ni les genres propres au fichier.
- `identification` :
  - `automatic` : la file peut chercher `work.title` et associer une correspondance exacte ; un choix manuel reste possible.
  - `manual` : jamais cherché automatiquement ; le fichier est mis « à vérifier ». Un choix explicite (utilisateur, ou identité confirmée par un service de téléchargement) peut l’identifier.
  - `local` : le fichier garde sa fiche locale. Ni identification automatique ni choix manuel, par exemple un fichier contenant plusieurs épisodes.

Un fichier refusé (`accepted:false`) ne porte ni `work` ni `identification`.

**Tout lien manuel compte comme une identification**, sans exception : choix d’une fiche, identité confirmée par un service de téléchargement, association d’un morceau à un album (depuis la 0.0.102). L’association d’album vérifie la décision de chaque fichier du groupe. Un seul fichier `local` ou sans décision fait refuser toute l’opération, et rien n’est enregistré. La décision lue doit aussi être encore celle qui est stockée au moment de l’écriture.

## Compatibilité avec la v1

- Un module v1 reste accepté, mais il **ne déclare rien**. Les champs absents ne valent pas « œuvre entière ». Ses fichiers ne sont ni cherchés ni identifiables, et ne créent pas de nouvelle œuvre. Ils sont comptés « à réanalyser » dans le suivi des fiches, avec une explication. Les œuvres déjà connues restent affichées, sans modification.
- La décision est enregistrée avec la fiche du fichier et conservée lors de l’enrichissement par un fournisseur. Chaque analyse la remplace par celle du module choisi à ce moment-là : elle est retirée si ce module est en v1. Le reste de la fiche n’est pas modifié : identification, choix manuel et progression.
- Une écriture fondée sur une décision qui a changé entre-temps est refusée en entier.
- Fiches enregistrées avant la 0.0.101 : au démarrage, le serveur relit leurs noms avec le module choisi, sans accès aux fichiers ni au réseau. Il n’écrit que la décision. Un module v1, désactivé ou remplacé pendant cette relecture n’écrit rien.
- Les reconnaisseurs fournis passent en 0.2.0 (v2). La migration 53 ne met à jour qu’une copie fournie intacte en 0.1.0, sans changer son activation. Elle ne recrée pas un module retiré et ne remplace ni un module importé ni un choix explicite. Les archives et versions déjà publiées ne sont pas modifiées.

Règles des familles fournies : Films, l’œuvre est le fichier (`automatic`). Séries, un épisode est une partie de la série, cherchée par son titre ; plusieurs épisodes dans un fichier, `local` ; pas de titre de série, `manual`. Musique, la fiche de piste vaut pour elle-même ; les albums viennent du composant de catalogue.
