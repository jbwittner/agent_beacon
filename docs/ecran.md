| <img src="captures/15-attente-mesure.png" width="240" alt="En attente, mesure prévue"> | **En attente, mesure prévue.** L'hôte n'a encore aucune mesure (premier lancement, requêtes limitées par Anthropic) mais annonce la prochaine dans son battement (`next_in_s`) : « Mesure dans 14 min », décompté par le Beacon, puis « Mesure en cours ». |
# Ce que montre l'écran

Toutes les images viennent du simulateur. Elles sont régénérées par
`./dev.sh shots`, qui rejoue `scenarios/captures.txt` ; c'est
le même code que sur la carte. Après une modification de l'interface,
relancer la commande et vérifier les images avant de committer.

## Lecture de la vue quotas

<img src="captures/03-quotas.png" width="320" alt="Vue quotas">

| Élément | Sens |
|---|---|
| Mascotte orange + « Claude » | fournisseur affiché (#4) |
| Anneau extérieur | fenêtre **5 h** : longueur = part utilisée ; vert sous 80 % |
| Anneau intérieur | fenêtre **7 jours** : longueur = part utilisée ; bleu sous 80 % |
| Grand chiffre | part utilisée de la fenêtre 5 h |
| « 5 h · utilisé », « 7 jours · utilisé » | fenêtre et sens de la valeur (utilisé, pas restant) ; leur couleur (vert, bleu) ne change jamais et relie chaque légende à son anneau |
| « reset dans … » | temps restant avant le reset de la fenêtre, décompté par le Beacon |

Durées : `3 j 4 h`, `1 h 05`, `12 min`, `< 1 min`, arrondies à
l'inférieur (le reset n'est jamais annoncé plus tard qu'en réalité).

## Seuils de consommation

Décision JB pour les premiers essais (#12) : la couleur de chaque anneau
signale la consommation de sa fenêtre, indépendamment de l'autre.

| Pourcentage affiché | Anneau |
|---|---|
| moins de 80 % | couleur de la fenêtre (vert 5 h, bleu 7 jours) |
| de 80 % à 94 % | **jaune** |
| 95 % et plus | **rouge** |
| donnée absente ou périmée | gris, sans valeur |

Le seuil s'applique au pourcentage **affiché** (arrondi) : un « 80 % » à
l'écran est toujours jaune. Le pourcentage reste écrit en clair, pour que le
signal ne repose pas sur la couleur seule.

| | |
|---|---|
| <img src="captures/07-seuils.png" width="240" alt="Seuils"> | **5 h à 85 %** : anneau extérieur jaune. **7 jours à 96 %** : anneau intérieur rouge. |

## Liaison (#11)

| | |
|---|---|
| <img src="captures/01-deconnecte.png" width="240" alt="Déconnecté"> | **Déconnecté.** Au démarrage, ou après 30 s sans message. Aucun quota affiché, mascotte grise et immobile. |
| <img src="captures/02-attente-donnees.png" width="240" alt="En attente de données"> | **En attente de données.** L'hôte parle (battements), mais aucun quota n'a encore été reçu depuis la (re)connexion. |

## Données absentes ou périmées (#12)

Règle : une information que la source n'a pas fournie est grisée, sans
valeur. Elle n'est jamais présentée comme 0 %.

| | |
|---|---|
| <img src="captures/04-fenetre-absente.png" width="240" alt="Fenêtre absente"> | **Fenêtre absente.** Le message ne contient pas `seven_day` : la fenêtre reste identifiée, mais grisée avec « donnée absente ». L'autre fenêtre reste affichée normalement. |
| <img src="captures/05-reset-inconnu.png" width="240" alt="Reset inconnu"> | **Reset inconnu.** `used` est fourni, pas `reset_in_s` : la valeur est affichée, le reset est signalé inconnu. |
| <img src="captures/06-reset-atteint.png" width="240" alt="Reset atteint"> | **Reset atteint.** Le compte à rebours est arrivé à zéro sans nouveau message : la valeur décrit une fenêtre terminée, elle est retirée et grisée. |

## Quotas illisibles côté PC (#14)

La liaison est active, mais `beacon-host` ne peut pas lire les quotas tant que
l'utilisateur n'a pas agi. Le message `quota` porte un `status` (voir
[protocole.md](protocole.md)) : l'état remplace les quotas, mascotte grise.
Le prochain `quota` sans `status` réaffiche les quotas, sans action sur le
Beacon.

| | |
|---|---|
| <img src="captures/10-en-veille.png" width="240" alt="En veille"> | **En veille.** Le jeton de Claude Code est expiré ; Claude Code le renouvellera à sa prochaine utilisation (`token_expired`). |
| <img src="captures/11-acces-refuse.png" width="240" alt="Accès Claude refusé"> | **Accès Claude refusé.** Anthropic refuse le jeton, même relu (`auth_refused`). |
| <img src="captures/12-claude-code-introuvable.png" width="240" alt="Claude Code introuvable"> | **Claude Code introuvable.** Identifiants de Claude Code absents ou illisibles sur le PC (`no_credentials`). Un `status` inconnu du firmware donne « Quotas indisponibles — Voir beacon-host sur le PC ». |

Une erreur passagère (réseau, serveur, requêtes limitées) n'a pas d'écran
dédié : la dernière mesure reste affichée, grisée avec son âge quand elle
vieillit (ci-dessous).

## Mesure ancienne et minuteur

L'hôte indique l'âge de la mesure et l'heure de la prochaine (voir
[protocole.md](protocole.md), `age_s` et `next_in_s`) ; le Beacon décompte
entre deux messages. Sans ces informations (API de test, ancien hôte), la
ligne du bas n'apparaît pas.

| | |
|---|---|
| <img src="captures/13-minuteur.png" width="240" alt="Minuteur"> | **Minuteur.** « mise à jour dans 7 min » : prochaine mesure prévue par l'hôte (toutes les 10 min, plus espacées si Anthropic limite les requêtes). « mise à jour en cours » une fois l'échéance passée. |
| <img src="captures/14-mesure-ancienne.png" width="240" alt="Mesure ancienne"> | **Mesure ancienne.** Au-delà de 20 min, les valeurs restent affichées mais tout est gris, sans couleur de seuil (ici 85 %, qui serait jaune) ; la ligne du bas donne l'âge et la prochaine tentative. Au reset d'une fenêtre, sa valeur disparaît (« reset atteint »). |

## Cas particuliers

| | |
|---|---|
| <img src="captures/08-depassement.png" width="240" alt="Dépassement"> | **Dépassement.** `used` > 1 : la valeur réelle est affichée (108 %), l'anneau est plein et rouge. |
| <img src="captures/09-donnees-de-test.png" width="240" alt="Données de test"> | **Données de test.** Le message porte `"test": true` : un bandeau rappelle qu'il s'agit d'une fixture, pas d'une mesure Claude réelle. |
