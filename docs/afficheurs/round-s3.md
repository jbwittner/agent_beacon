# Écran rond Waveshare 2,1" (ESP32-S3, 480×480)

Le petit écran d'Agent Beacon : les quotas d'un fournisseur à la fois en anneaux, ses agents, et (S25) les notifications en plein écran. Il ne répond pas aux permissions (`can_reply` faux). Son code vit dans [`displays/round-s3/`](../../displays/round-s3/) ; ce qu'il partage avec le CrowPanel (protocole, liaison, pages, mascottes, simulateur) est dans [`displays/common/`](commun.md).

État : **simulateur** (S24–S25). La refonte montrée sur maquettes et validée ([conception](../superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md#et-lécran-rond)) est faite : une page par fournisseur avec ses anneaux colorés par niveau, points de page, glissement, page Agents, mascottes, pause (S24) ; notifications plein écran en file, un appui = la suivante, sons, message du serveur, écran de démarrage, « Déconnecté » et refus (S25). Reste la carte (S26).

## Organisation

| Chemin | Rôle |
| --- | --- |
| `lv_conf.h` | réglages de LVGL 9.5, ceux du CrowPanel (RGB565, Montserrat 48 de LVGL) ; ceux du poste sous `BEACON_SIM` ; le firmware (S26) le lira aussi |
| `ui/` | la mise en page : `screen.*` (pages, points de page, glissement, anneau de pause, ce qui passe devant les pages), `notice_view.*` (notifications plein écran), `cover.*` (plein écran à mascottes : démarrage, message, Déconnecté, refus), `page_quota.*` (page d'un fournisseur), `page_agents.*` (page Agents), `layout.*` (géométrie, pastilles, rangée « en cours / attend »), `hello.h` (le `hello` de la carte et du simulateur) ; LVGL et `displays/common` seulement, ni pilote, ni SDL, ni port |
| `ui/fonts/` | polices Montserrat Medium 16, 20, 28 avec les accents et les symboles `LV_SYMBOL_*` (`./dev.sh fonts round-s3`, une taille par ligne de `tailles`) ; le grand pourcentage est la Montserrat 48 de LVGL (ASCII : chiffres, espace, %) |
| `sim/main.cpp` | le simulateur : branche `ui/` (480×480, cadran rond, son `hello`) au simulateur commun `displays/common/host/lvgl_sim.*` |

Le `hello` ([`ui/hello.h`](../../displays/round-s3/ui/hello.h), vérifié contre [`protocol/examples/hello-round-s3.json`](../../protocol/examples/hello-round-s3.json) par les tests C++) annonce `quotas`, `agents`, `notifications`, `requests` (comptes à rebours des demandes) et `sessions` (page Agents), 16 384 octets, sons, pas de réponse.

## Simulateur

```bash
./dev.sh sim round-s3                        # fenêtre 480×480 reliée au serveur en marche
./dev.sh captures round-s3 -o docs/afficheurs/round-s3 displays/scenarios/rond.txt
./dev.sh captures round-s3 -o docs/afficheurs/round-s3 displays/scenarios/rond-etats.txt
```

Même simulateur que le CrowPanel ([fenêtre, captures, options](crowpanel-p4.md#simulateur)), avec ces défauts : identifiant `sim-round-s3`, modèle `round-s3`, 16 384 octets, sans réponse. La souris fait le doigt : glisser bouton enfoncé change de page. Dans les captures, les coins hors du cadran sont transparents (la dalle ne les montre pas), ce qui vérifie au passage que rien ne déborde du disque. Compilation : comme le [CrowPanel](crowpanel-p4.md#compilation-sur-le-poste) (`.build/sim-round-s3/`, même LVGL, même `displays/sim.mk`).

## Mise en page

```mermaid
flowchart LR
    C["Claude<br/>(5 h, 7 jours)"] -- "glisser à gauche" --> P["Copilot<br/>(mois)"]
    P -- "glisser à gauche" --> A["Agents"]
    A -- "glisser à droite" --> P
    P -- "glisser à droite" --> C
```

- **Une page par fournisseur** de la rubrique `quotas`, dans l'ordre du serveur (Claude, Copilot, puis les autres), puis la page **Agents**. Les **points de page** en haut disent où l'on est (aucun avec une seule page). Un **glissement** horizontal passe à la voisine, sans boucler (comme les onglets du CrowPanel, `displays/common/pager.*`).
- La page choisie **reste** jusqu'au glissement suivant, même d'un instantané à l'autre, comme sur l'ancien rond ; elle ne revient à la première que si elle disparaît de l'instantané.
- La page n'est reconstruite que si ce qu'elle montre change (la mascotte ne repart pas de zéro à chaque instantané) ; les comptes à rebours de la page Agents avancent sur place.

### Page d'un fournisseur

| | |
| --- | --- |
| <img src="round-s3/rond-claude.png" width="240" alt="Claude"> | **Claude.** Anneau extérieur épais : la fenêtre 5 h ; intérieur fin : 7 jours. Longueur = `arc` du serveur, **couleur = niveau** (`normal` vert, `warning` orange, `critical` rouge, gris sinon). Mascotte et nom, puis les agents de ce fournisseur : pastille verte « 1 en cours », cloche orange « 1 attend ». Au centre, la valeur, la légende du serveur suivie de « utilisé » (dans la couleur du niveau, comme son anneau), le reset ; en bas le minuteur de la prochaine mesure et le bandeau « données de test » s'il y a lieu. |
| <img src="round-s3/rond-copilot.png" width="240" alt="Copilot"> | **Copilot.** Un seul anneau, le mois : valeur, légende, compteur de crédits, reset. |
| <img src="round-s3/rond-seuils.png" width="240" alt="Niveaux"> | **Niveaux.** 5 h à 85 % : orange ; 7 jours à 96 % : rouge. Le seuil est celui du serveur (pourcentage arrondi) : l'écran ne recalcule rien. La valeur reste écrite, la couleur n'est jamais seule à porter le signal. |
| <img src="round-s3/rond-copilot-critique.png" width="240" alt="Copilot critique"> | **Critique.** Copilot en dépassement (108 %, anneau plein) : rouge, mascotte aux yeux fâchés. |
| <img src="round-s3/rond-perime.png" width="240" alt="Mesure ancienne"> | **Mesure ancienne** (plus de 20 min, niveau `stale`) : anneaux et légendes gris, valeurs gardées, mascotte grise et immobile ; le minuteur dit l'âge. |
| <img src="round-s3/rond-illisible.png" width="240" alt="Quota illisible"> | **Quota illisible** : le message du serveur (`title`, `detail`) à la place des valeurs, anneaux vides. |
| <img src="round-s3/rond-attente.png" width="240" alt="Rien de mesuré"> | **Rien encore mesuré** : « En attente de données », mascotte grise. |
| <img src="round-s3/rond-pause.png" width="240" alt="Pause"> | **Pause** : points orange au bord du cadran et « EN PAUSE » sous le nom, sur toutes les pages (les nombres seuls à côté, faute de place). |

La mascotte suit la règle commune ([CrowPanel](crowpanel-p4.md#mise-en-page)) : elle bouge quand un agent de son fournisseur travaille, montre « ! » quand l'un attend, se fâche (Copilot) sur un quota critique, grise sur une mesure ancienne ou absente, immobile sinon.

### Page Agents

| | |
| --- | --- |
| <img src="round-s3/rond-agents.png" width="240" alt="Agents"> | **Agents en cours**, dans l'ordre du serveur (qui attend d'abord) : pastille du fournisseur, titre de la session (sans les détails de session : l'outil et son origine), et à droite la durée ou, pour qui attend, le compte à rebours de sa demande (cloche orange). En bas, ce qui n'a pas de ligne : « +N au repos ». |
| <img src="round-s3/rond-agents-plein.png" width="240" alt="Agents, page pleine"> | **Page pleine** : cinq lignes, puis « +3 en cours · +1 au repos » (et « +N autres » pour les sessions retirées par le serveur pour tenir dans la taille). |
| <img src="round-s3/rond-agents-compteurs.png" width="240" alt="Sans la rubrique sessions"> | **Rubrique `sessions` décochée** dans la fiche de l'écran : une ligne par fournisseur avec ses compteurs. |
| <img src="round-s3/rond-agents-vide.png" width="240" alt="Aucun agent"> | **Aucun agent en cours.** |

### Notifications

Quand une notification est dans la file (rubrique `notifications`), elle passe devant les pages, quelle que soit la page choisie : la plus urgente d'abord, dans l'ordre du serveur (permission, question, échec, fin, puis la plus ancienne). Tout l'écran prend la couleur de sa sorte, textes en encre sombre, pour se voir de loin.

| | |
| --- | --- |
| <img src="round-s3/rond-notif-permission.png" width="240" alt="Autorisation demandée"> | **Autorisation demandée** dans Claude Code alors que Copilot est choisi. Sur la pastille sombre : la mascotte du fournisseur (« ! » pour ce qui attend) et l'origine. Puis le titre, la session, le début de la commande, « depuis 1 min » ; l'anneau au bord se vide jusqu'à ce que le serveur rende la main à l'outil (`remaining_s` de la demande). « +2 » : deux autres attendent derrière. |
| <img src="round-s3/rond-notif-question.png" width="240" alt="Question posée"> | **Après un appui** : la permission est acquittée (`dismiss`), la question d'opencode s'affiche aussitôt, sans attendre l'instantané suivant. |
| <img src="round-s3/rond-notif-termine.png" width="240" alt="Terminé"> | **Terminé**, vert, « il y a 25 min », sans anneau (pas de demande). Dernière de la file : « toucher : masquer ». |
| <img src="round-s3/rond-notif-masquee.png" width="240" alt="Retour aux pages"> | **Après le dernier appui** : retour à la page choisie (Copilot). |
| <img src="round-s3/rond-notif-echec.png" width="240" alt="Échec"> | **Échec**, rouge ; le titre trop long finit par « … ». |

- **Un appui** n'importe où acquitte la notification affichée et montre la suivante ; un glissement ne fait rien (rien n'est retiré par erreur). L'écran garde cachées celles qu'il a acquittées tant qu'elles restent dans l'instantané ; si l'acquittement n'a pas pu partir (port), elle reste affichée. Acquitter une permission ne la refuse pas : elle reste en attente dans l'outil et sur les autres écrans.
- **À son arrivée**, une notification neuve fait pulser le fond 6 s (pas au premier instantané d'une liaison : rien de neuf à la connexion).
- **Son** : le serveur donne dans `sound` la sorte la plus urgente apparue, une fois. Le buzzer de la carte ne fait que marche / arrêt : la sorte se reconnaît aux bips, ceux de l'ancien rond (`displays/common/beeps.*`) : permission deux bips courts (80 ms), question un bip court, échec un bip long (400 ms), fin un bip très court (40 ms). Le simulateur écrit « ♪ son : permission » sur sa sortie ; la carte les jouera en S26.

### Message, démarrage, Déconnecté

| | |
| --- | --- |
| <img src="round-s3/rond-message.png" width="240" alt="Message du serveur"> | **Message du serveur** (`message`) : devant tout, notifications comprises, avec les deux mascottes. Un appui le masque ; il revient si le serveur en envoie un autre. |
| <img src="round-s3/rond-demarrage.png" width="240" alt="Démarrage"> | **Démarrage** : les deux mascottes, la version du firmware, le modèle et l'identifiant (celui de la fiche dans l'onglet Afficheurs du serveur), jusqu'au premier instantané. |
| <img src="round-s3/rond-deconnecte.png" width="240" alt="Déconnecté"> | **Déconnecté** : 30 s sans message du serveur ; tout ce qui avait été reçu est oublié. Fonds des anneaux, mascotte grise du fournisseur choisi. |
| <img src="round-s3/rond-refus.png" width="240" alt="Refusé"> | **Refusé** : le texte de l'`error` du serveur (protocole, identifiant déjà relié), jusqu'au prochain instantané. |

Démarrage, Déconnecté et refus absorbent les touchers : rien ne change dessous.

## Comparaison avec v1.4.0

| v1.4.0 | Refonte |
| --- | --- |
| <img src="round-s3/v1.4.0/03-quotas.png" width="200" alt="v1.4.0 Claude"> | <img src="round-s3/rond-claude.png" width="200" alt="Claude"> |
| <img src="round-s3/v1.4.0/07-seuils.png" width="200" alt="v1.4.0 seuils"> | <img src="round-s3/rond-seuils.png" width="200" alt="Niveaux"> |
| <img src="round-s3/v1.4.0/17-copilot.png" width="200" alt="v1.4.0 Copilot"> | <img src="round-s3/rond-copilot.png" width="200" alt="Copilot"> |
| <img src="round-s3/v1.4.0/14-mesure-ancienne.png" width="200" alt="v1.4.0 mesure ancienne"> | <img src="round-s3/rond-perime.png" width="200" alt="Mesure ancienne"> |
| <img src="round-s3/v1.4.0/12-claude-code-introuvable.png" width="200" alt="v1.4.0 quota illisible"> | <img src="round-s3/rond-illisible.png" width="200" alt="Quota illisible"> |
| <img src="round-s3/v1.4.0/22-notif-autorisation.png" width="200" alt="v1.4.0 autorisation"> | <img src="round-s3/rond-notif-permission.png" width="200" alt="Autorisation demandée"> |
| <img src="round-s3/v1.4.0/25-notif-echec.png" width="200" alt="v1.4.0 échec"> | <img src="round-s3/rond-notif-echec.png" width="200" alt="Échec"> |
| <img src="round-s3/v1.4.0/26-notif-suivante.png" width="200" alt="v1.4.0 notification suivante"> | <img src="round-s3/rond-notif-termine.png" width="200" alt="Terminé"> |
| <img src="round-s3/v1.4.0/29-message.png" width="200" alt="v1.4.0 message"> | <img src="round-s3/rond-message.png" width="200" alt="Message du serveur"> |
| <img src="round-s3/v1.4.0/01-deconnecte.png" width="200" alt="v1.4.0 Déconnecté"> | <img src="round-s3/rond-deconnecte.png" width="200" alt="Déconnecté"> |

Captures v1.4.0 tirées du tag (`docs/captures/` de `v1.4.0`). Gardé : géométrie des anneaux (464 et 412 px), points de page, mascottes au pixel près, une page par fournisseur, glissement, la page reste choisie, grand pourcentage, reset, minuteur, bandeau de test, message à la place des valeurs illisibles ; notifications plein écran dans la couleur de leur sorte, la plus urgente d'abord, « +N », un appui = la suivante puis retour aux quotas, un glissement n'y fait rien, un son par arrivée (mêmes bips), message plein écran devant tout et masqué par un appui, « Déconnecté » avec la mascotte grise du fournisseur choisi. Le scénario `rond-notifications.txt` rejoue la séquence des captures 22 à 29 et 01 de l'ancien rond. Changé, comme validé sur maquettes :

- **Couleur des anneaux = niveau** (vert, orange, rouge, gris) au lieu d'une couleur par fenêtre qui ne passait au jaune puis au rouge qu'aux seuils ; les légendes prennent la couleur de leur anneau.
- La **pastille du nombre d'agents** devient « ● N en cours » et « 🔔 N attend » sous le nom.
- **Page Agents** en plus, dernier point de page.
- La **mascotte** bouge quand un agent travaille (elle bougeait dès que la mesure était à jour), et réagit : « ! » quand un agent attend, Copilot fâché sur un quota critique.
- Légendes et textes viennent du serveur (« Session 5 h · utilisé » au lieu de « 5 h · utilisé ») ; l'écran ne calcule ni seuil ni durée.
- **Pause** visible (anneau de points orange) : l'ancien hôte n'en avait pas.
- **Notification** : la commande en attente et un anneau qui décompte le temps avant que le serveur rende la main à l'outil ; le fond pulse à l'arrivée ; « toucher : suivante » ; l'origine (« Claude · Desktop ») au lieu du nom du fournisseur et de son compteur.
- **Démarrage** jusqu'au premier instantané, avec l'identifiant de l'écran, au lieu de 4 s fixes ; le simulateur des captures n'a plus besoin de s'en passer.
- **Message** : titre « Message du serveur » (l'ancien hôte donnait un titre et un texte), « toucher : masquer ».
- Plus de fournisseur **désactivé** dans le protocole : un fournisseur absent de `quotas` n'a simplement pas de page.
