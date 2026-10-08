# Ce que montre l'écran

Toutes les images viennent du simulateur. Elles sont régénérées par
`./dev.sh shots`, qui rejoue `scenarios/captures.txt` ; c'est
le même code que sur la carte. Après une modification de l'interface,
relancer la commande et vérifier les images avant de committer.

## Quel écran s'affiche

Le Beacon choisit l'écran à chaque changement, et au moins une fois par
seconde pour les comptes à rebours. Les questions sont posées dans cet ordre
(`build_view`, `firmware/src/core/view_model.cpp`) :

```mermaid
flowchart TD
    A{"Écran de démarrage, 4 s ?"} -- oui --> A1["Nom et version"]
    A -- non --> B{"Ligne valide reçue depuis moins de 30 s ?"}
    B -- non --> B1["Déconnecté"]
    B -- oui --> C{"Message de l'hôte ?"}
    C -- oui --> C1["Message plein écran"]
    C -- non --> D{"Notification en file ?"}
    D -- oui --> D1["La notification la plus prioritaire"]
    D -- non --> E{"Quota reçu pour le fournisseur choisi ?"}
    E -- non --> E1["En attente de données"]
    E -- oui --> F{"Avec un status ?"}
    F -- oui --> F1["Quotas illisibles"]
    F -- non --> G{"Fournisseur choisi"}
    G -- Claude --> G1["Deux anneaux, 5 h et 7 jours"]
    G -- Copilot --> G2["Un anneau, crédits du mois"]
```

Un **appui n'importe où** agit sur ce qui est affiché, dans le même ordre
(dans le simulateur, le clic de la souris fait l'appui) :

```mermaid
flowchart LR
    T(["Appui"]) --> A{"Écran de démarrage ?"}
    A -- oui --> A1["Le passe"]
    A -- non --> B{"Message de l'hôte affiché ?"}
    B -- oui --> B1["Retire le message"]
    B -- non --> C{"Notification affichée ?"}
    C -- oui --> C1["La retire, la suivante s'affiche"]
    C -- non --> D["Rien"]
```

Un **glissement** horizontal (le doigt bouge d'au moins 50 px) change de
fournisseur : vers la gauche le suivant, vers la droite le précédent (avec
deux fournisseurs, les deux sens font de même). Seulement là où les **points
de page** sont montrés, au-dessus du logo : un point par fournisseur actif,
celui affiché en clair (un fournisseur désactivé par l'hôte n'en a pas, voir
[Fournisseur désactivé](#fournisseur-désactivé)). Sur l'écran de démarrage, il le passe comme un appui ; sur
un message de l'hôte, une notification ou « Déconnecté », il ne fait rien
(rien n'est retiré par erreur). Dans le simulateur, glisser avec la souris
bouton enfoncé.

## Vue quotas de Claude

<img src="captures/03-quotas.png" width="320" alt="Vue quotas">

| Élément | Sens |
|---|---|
| Points en haut | page affichée : un point par fournisseur, le clair est celui à l'écran ; un glissement passe à l'autre |
| Logo orange (la mascotte de Claude Code) + « Claude » | fournisseur affiché. La mascotte marche sur place et cligne des yeux tant que les quotas sont là ; grise et immobile sinon |
| Anneau extérieur | fenêtre **5 h** : longueur = part utilisée ; vert sous 80 % |
| Anneau intérieur | fenêtre **7 jours** : longueur = part utilisée ; bleu sous 80 % |
| Grand chiffre | part utilisée de la fenêtre 5 h |
| « 5 h · utilisé », « 7 jours · utilisé » | fenêtre et sens de la valeur (utilisé, pas restant) ; leur couleur (vert, bleu) ne change jamais et relie chaque légende à son anneau |
| « reset dans … » | temps restant avant le reset de la fenêtre, décompté par le Beacon |
| Bas d'écran | prochaine mesure et âge de la mesure, si l'hôte les donne (voir [Mesure ancienne et minuteur](#mesure-ancienne-et-minuteur)) |

Durées : `3 j 4 h`, `1 h 05`, `12 min`, `< 1 min`, arrondies à
l'inférieur (le reset n'est jamais annoncé plus tard qu'en réalité).

## Seuils de consommation

La couleur de chaque anneau signale la consommation de sa fenêtre,
indépendamment de l'autre.

| Pourcentage affiché | Anneau |
|---|---|
| moins de 80 % | couleur de la fenêtre (vert 5 h, bleu 7 jours, violet Copilot) |
| de 80 % à 94 % | **jaune** |
| 95 % et plus | **rouge** |
| mesure ancienne (plus de 20 min) | gris, valeur gardée |
| donnée absente ou reset atteint | gris, sans valeur |

Le seuil s'applique au pourcentage **affiché** (arrondi) : un « 80 % » à
l'écran est toujours jaune. Le pourcentage reste écrit en clair, pour que le
signal ne repose pas sur la couleur seule.

| | |
|---|---|
| <img src="captures/07-seuils.png" width="240" alt="Seuils"> | **5 h à 85 %** : anneau extérieur jaune. **7 jours à 96 %** : anneau intérieur rouge. |

## Copilot et glissement

Le Beacon montre un fournisseur à la fois : Claude au démarrage, puis un
**glissement sur l'écran** passe à Copilot, un autre revient à Claude ; le
second point de page s'allume. Le choix reste jusqu'au prochain glissement,
même après une perte de liaison. L'hôte
peut aussi imposer le fournisseur affiché (`show`, voir
[protocole.md](protocole.md#fournisseur-affiché--show)) : c'est ce que fait le
scénario de démonstration.

Copilot n'a qu'une fenêtre, les crédits premium du mois : un seul anneau
(violet sous 80 %, mêmes seuils que Claude), le pourcentage utilisé, et le
compte des crédits consommés sur ceux inclus. Le logo est la mascotte de
Copilot CLI en pixel art (tête magenta, lunettes cyan, yeux verts) : quand
les données sont là, elle regarde à gauche puis à droite toutes les 4 s et
cligne des yeux toutes les 2,5 s.

| | |
|---|---|
| <img src="captures/17-copilot.png" width="240" alt="Copilot"> | **Crédits du mois.** 40 % utilisés, 2 371 crédits sur 6 000, reset le 1er du mois (minuit UTC). Sans compteur fourni par l'hôte, la ligne des crédits n'apparaît pas. |
| <img src="captures/18-copilot-seuil.png" width="240" alt="Copilot, seuil"> | **Seuil.** 87 % : anneau jaune ; rouge à partir de 95 %. En dépassement (autorisé par l'organisation), la valeur réelle est affichée (108 %, 324 / 300). |
| <img src="captures/16-copilot-attente.png" width="240" alt="Copilot en attente"> | **En attente.** Claude a ses quotas, Copilot pas encore : l'écran de Copilot dit quand arrivera sa mesure. |
| <img src="captures/19-copilot-introuvable.png" width="240" alt="Copilot introuvable"> | **Copilot introuvable.** Pas de jeton Copilot dans OpenCode sur le PC (`no_credentials`). Jeton refusé par GitHub, ou compte sans Copilot : « Accès Copilot refusé — Reconnecte OpenCode ». |

### Fournisseur désactivé

Un fournisseur désactivé dans la configuration de `beacon-host` (D52) arrive
avec `status: "disabled"` (voir
[protocole.md](protocole.md#quotas-illisibles--status)) : il n'a pas d'écran,
il **sort de la rotation**. S'il était affiché, le suivant actif prend sa
place ; avec un seul fournisseur actif, plus de points de page et le
glissement ne fait rien. Ses notifications s'affichent toujours, avec son
logo. Son prochain `quota` sans `status` le remet dans la rotation ; une perte
de liaison aussi (tout est oublié, les deux sont actifs jusqu'aux prochaines
lignes). Si l'hôte désactivait les deux (il le refuse), le fournisseur choisi
afficherait « Désactivé — Voir beacon-host sur le PC ».

| | |
|---|---|
| <img src="captures/28-copilot-desactive.png" width="240" alt="Copilot désactivé"> | **Copilot désactivé** alors qu'il était affiché : Claude prend sa place, seul, sans points de page. |

## Démarrage et liaison

Au démarrage, la carte affiche **pendant 4 s** le nom de l'application et sa
version : « Agent Beacon », « Version v1.1.0 » (le tag git le plus proche ;
« v1.1.0-6-g3d8910d-dirty » entre deux versions), sur l'écran des messages de
l'hôte. Un appui le passe. Les lignes reçues pendant ce temps s'appliquent
dessous. Le simulateur sans fenêtre (captures) s'en passe.

| | |
|---|---|
| <img src="captures/01-deconnecte.png" width="240" alt="Déconnecté"> | **Déconnecté.** Au démarrage, ou après 30 s sans message. Aucun quota affiché, logo gris et immobile (celui du fournisseur choisi), sans nom. Tout ce qui avait été reçu est oublié : rien ne revient à la reconnexion. |
| <img src="captures/02-attente-donnees.png" width="240" alt="En attente de données"> | **En attente de données.** L'hôte parle (battements), mais aucun quota du fournisseur affiché n'a encore été reçu depuis la (re)connexion : « Liaison USB active », logo gris. |
| <img src="captures/15-attente-mesure.png" width="240" alt="En attente, mesure prévue"> | **En attente, mesure prévue.** L'hôte n'a encore aucune mesure (premier lancement, requêtes limitées par Anthropic) mais annonce la prochaine dans son battement (`next_in_s`) : « Mesure dans 14 min », décompté par le Beacon, puis « Mesure en cours ». |

## Données absentes ou périmées

Règle : une information que la source n'a pas fournie est grisée, sans
valeur. Elle n'est jamais présentée comme 0 %.

| | |
|---|---|
| <img src="captures/04-fenetre-absente.png" width="240" alt="Fenêtre absente"> | **Fenêtre absente.** Le message ne contient pas `seven_day` : la fenêtre reste identifiée, mais grisée avec « donnée absente ». L'autre fenêtre reste affichée normalement. |
| <img src="captures/05-reset-inconnu.png" width="240" alt="Reset inconnu"> | **Reset inconnu.** `used` est fourni, pas `reset_in_s` : la valeur est affichée, le reset est signalé inconnu. |
| <img src="captures/06-reset-atteint.png" width="240" alt="Reset atteint"> | **Reset atteint.** Le compte à rebours est arrivé à zéro sans nouveau message : la valeur décrit une fenêtre terminée, elle est retirée et grisée. |

## Mesure ancienne et minuteur

L'hôte indique l'âge de la mesure et l'heure de la prochaine (voir
[protocole.md](protocole.md), `age_s` et `next_in_s`) ; le Beacon décompte
entre deux messages. Sans ces informations (API de test, ancien hôte), la
ligne du bas n'apparaît pas.

| | |
|---|---|
| <img src="captures/13-minuteur.png" width="240" alt="Minuteur"> | **Minuteur.** « Maj : 7 min » : prochaine mesure prévue par l'hôte (Claude toutes les 10 min, plus espacées si Anthropic limite les requêtes ; Copilot toutes les 2 min). « Maj : en cours » une fois l'échéance passée. |
| <img src="captures/14-mesure-ancienne.png" width="240" alt="Mesure ancienne"> | **Mesure ancienne.** Au-delà de 20 min, les valeurs restent affichées mais tout est gris, sans couleur de seuil (ici 85 %, qui serait jaune) ; la ligne du bas donne l'âge et la prochaine tentative (« il y a 25 min · Maj : 4 min »). Au reset d'une fenêtre, sa valeur disparaît (« reset atteint »). |

## Quotas illisibles côté PC

La liaison est active, mais `beacon-host` ne peut pas lire les quotas tant que
l'utilisateur n'a pas agi. Le message `quota` porte un `status` (voir
[protocole.md](protocole.md#quotas-illisibles--status)) : l'état remplace les
quotas, logo gris. Le prochain `quota` sans `status` réaffiche les quotas,
sans action sur le Beacon.

| | |
|---|---|
| <img src="captures/10-en-veille.png" width="240" alt="En veille"> | **En veille.** Le jeton de Claude Code est expiré ; Claude Code le renouvellera à sa prochaine utilisation (`token_expired`). |
| <img src="captures/11-acces-refuse.png" width="240" alt="Accès Claude refusé"> | **Accès Claude refusé.** Anthropic refuse le jeton, même relu (`auth_refused`). |
| <img src="captures/12-claude-code-introuvable.png" width="240" alt="Claude Code introuvable"> | **Claude Code introuvable.** Identifiants de Claude Code absents ou illisibles sur le PC (`no_credentials`). Un `status` inconnu du firmware donne « Quotas indisponibles — Voir beacon-host sur le PC ». |

Une erreur passagère (réseau, serveur, requêtes limitées) n'a pas d'écran
dédié : la dernière mesure reste affichée, grisée avec son âge quand elle
vieillit (voir [Mesure ancienne et minuteur](#mesure-ancienne-et-minuteur)).

## Cas particuliers

| | |
|---|---|
| <img src="captures/08-depassement.png" width="240" alt="Dépassement"> | **Dépassement.** `used` > 1 : la valeur réelle est affichée (108 %), l'anneau est plein et rouge. |
| <img src="captures/09-donnees-de-test.png" width="240" alt="Données de test"> | **Données de test.** Le message porte `"test": true` : un bandeau rappelle qu'il s'agit d'une fixture, pas d'une mesure réelle. |

## Agents en cours

Une pastille à côté du nom du fournisseur compte les **agents qui travaillent
sur le PC** pour son outil : sessions Claude Code sur l'écran Claude, sessions
OpenCode sur un modèle GitHub Copilot sur l'écran Copilot, sous-agents exclus
(comptées par `beacon-host`, voir [hote.md](hote.md#agents-en-cours)). Elle
suit le démarrage et la fin d'un agent en 2 à 3 s, sur tous les écrans du
fournisseur sauf « Déconnecté » et le message de l'hôte, y compris « En
attente de données », les quotas illisibles et les notifications : les agents
ne dépendent pas des quotas. À zéro, ou si l'hôte ne compte pas, pas de
pastille ; au-delà de 99, « 99+ ». Un nombre seul : un mot en plus ferait
sortir l'en-tête de Claude du disque libre, au ras de l'anneau 7 jours.

| | |
|---|---|
| <img src="captures/20-agents-claude.png" width="240" alt="Agents Claude Code"> | **Deux sessions Claude Code** en train de travailler. |
| <img src="captures/21-agents-copilot.png" width="240" alt="Agents OpenCode"> | **Une session OpenCode** active, sur l'écran Copilot. |

## Notifications d'agents

Quand une session Claude Code ou OpenCode a besoin de toi, la notification
**remplace les quotas**, quel que soit le fournisseur choisi : logo, nom et
pastille du fournisseur de la session sur une pastille sombre, **tout l'écran
dans la couleur de la notification** (textes en encre sombre), sans anneau ni
bas d'écran : visible de loin (relevé par `beacon-host`, voir
[hote.md](hote.md#notifications)).

| Notification | Couleur | Temps | Son |
|---|---|---|---|
| Autorisation demandée | orange | « depuis 3 min » | deux bips courts |
| Question posée | bleu | « depuis 3 min » | un bip court |
| Échec (OpenCode seulement) | rouge | « il y a 5 min » | un bip long |
| Terminé | vert | « il y a 5 min » | un bip très court |

Sous le titre : le projet (dossier de la session), le nom ou le titre de la
session, puis le temps écoulé (« à l'instant » sous une minute). Un texte trop
long finit par « ... ». S'il y a plusieurs notifications, la plus urgente
s'affiche (dans l'ordre du tableau, puis la plus ancienne) et une pastille
« +N » compte celles qui suivent.

Une autorisation ou une question disparaît dès que tu as répondu ; un tour
terminé ou en échec, quand la session repart (l'hôte la lève). **Un appui**
retire la notification affichée seulement : la suivante prend sa place, et
après la dernière reviennent les quotas du fournisseur choisi. Une nouvelle
notification (autre session, nouvelle attente) réaffiche l'écran ; celles
déjà retirées ne reviennent pas. Débranché ou redémarré, le Beacon oublie sa
file : l'hôte ne renvoie rien.

Chaque notification qui arrive **sonne** (buzzer, une seule note, voir le
tableau). Plusieurs dans la même ligne : un seul son, celui de la plus
urgente. Rien ne sonne pour une levée, un appui ou les quotas.

| | |
|---|---|
| <img src="captures/22-notif-autorisation.png" width="240" alt="Autorisation demandée"> | **Autorisation demandée** dans Claude Code alors que Copilot est choisi ; « +1 » : un « Terminé » attend aussi côté Copilot. |
| <img src="captures/23-notif-question.png" width="240" alt="Question posée"> | **Question posée** par OpenCode, à l'instant. |
| <img src="captures/24-notif-termine.png" width="240" alt="Terminé"> | **Terminé** il y a 7 min : OpenCode attend ton prochain message. |
| <img src="captures/25-notif-echec.png" width="240" alt="Échec"> | **Échec** du tour ; le titre de session trop long est coupé. « +1 » : le « Terminé » d'une autre session suit. |
| <img src="captures/26-notif-suivante.png" width="240" alt="Notification suivante"> | **Après un appui** : l'échec est retiré, le « Terminé » s'affiche. |
| <img src="captures/27-notif-masquee.png" width="240" alt="Notifications masquées"> | **Après un second appui** : plus rien à montrer, retour aux quotas de Copilot. |

## Message de l'hôte

L'hôte peut afficher un **message plein écran** (`message`, voir
[protocole.md](protocole.md#message-plein-écran--message)) : les scénarios
s'ouvrent et se terminent ainsi, la démonstration aussi. Il passe devant tout,
notifications comprises : les deux logos animés, un titre et un texte qui
passe à la ligne, sans nom de fournisseur ni pastille. Il reste jusqu'à ce que
l'hôte le retire ou le remplace ; **un appui** le retire aussi (avant toute
notification). L'écran de démarrage utilise la même mise en page.

| | |
|---|---|
| <img src="captures/29-message.png" width="240" alt="Message de l'hôte"> | **Écran de titre** d'une démonstration. |
