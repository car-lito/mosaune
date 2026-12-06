# Recette isolée des paquets fournisseurs officiels

Essai dans l’interface de la migration volontaire de TMDB (0.8.0 → 0.9.0) et de MusicBrainz (adaptateur intégré → 1.0.0), avec les paquets signés fournis (E3, #3). Cet essai ne remplace pas les tests automatiques et n’autorise aucun déploiement sur le NAS.

## Lancer une instance isolée

```sh
node scripts/project.mjs build
node scripts/run-recette.mjs essai-1
```

- L’instance écoute sur `http://127.0.0.1:47900` (option `--port`) avec un catalogue vide dans `build/recette/essai-1/`, ignoré par Git. Elle n’ouvre jamais `data/`.
- Le code de création de l’administrateur s’affiche dans le terminal.
- Relancer la même commande reprend la même instance (essai de redémarrage). Supprimer le dossier pour repartir de zéro.
- Une clé TMDB saisie pour l’essai reste dans ce dossier. Ne pas ajouter de médias personnels, ni copier ce dossier dans un rapport.

## Parcours

1. **Avant migration.** Dans Fournisseurs, TMDB est en 0.8.0 et MusicBrainz porte la mention « adaptateur intégré ». Optionnel : saisir une clé TMDB et une langue.
2. **Paquets proposés.** Dans Extensions → À télécharger → « Inclus avec Mosaune », TMDB 0.9.0 et MusicBrainz 1.0.0 sont proposés. Rien n’a changé tant qu’ils ne sont pas installés.
3. **TMDB.** Installer 0.9.0. L’aperçu annonce : « Le fournisseur est actif et le restera après cette mise à jour », la restauration possible et le nouvel accès réseau. Après installation : version 0.9.0, version précédente 0.8.0, clé et langue conservées, accès en attente d’accord. Aucune recherche ne part avant l’accord ; après l’accord, une recherche de film fonctionne.
4. **MusicBrainz.** Installer 1.0.0. L’aperçu annonce « Le fournisseur restera actif après l’installation, avec ses choix actuels » et le nouvel accès réseau ; il ne parle ni d’installation désactivée ni de restauration (#19). Mêmes contrôles : accord demandé, recherche d’album après l’accord. Dans Modules d’analyse, la carte « Albums et artistes » (`music-results`) indique « Non utilisé » et garde son état.
5. **Redémarrage.** Arrêter (Ctrl+C) puis relancer la même commande : les deux versions et les accords sont conservés.
6. **Restauration.** Restaurer TMDB 0.8.0 : la clé reste, l’accord est redemandé. Après un redémarrage, TMDB reste en 0.8.0 (pas de mise à jour automatique).
7. **Thèmes.** Changer de thème et de mode : les cartes et l’aperçu des fournisseurs suivent les tokens du thème, sans couleur figée.

Variante utile : sur une seconde instance, mettre « Albums et artistes » en pause avant l’étape 4. L’aperçu doit annoncer « Le fournisseur sera installé désactivé » et l’accès réseau à autoriser ; MusicBrainz 1.0.0 doit s’installer en pause. Le même texte doit apparaître si le paquet est importé depuis un fichier (Fournisseurs → Installer un fournisseur) au lieu du dépôt.

## Rapport

Noter pour chaque étape : réussi, échec (message affiché), ou non essayé. Ne pas joindre de clé, d’adresse personnelle ni de capture contenant des données privées.
