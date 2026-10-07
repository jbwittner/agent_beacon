# Décisions et points ouverts

Choix faits pendant l'implémentation de
[#12](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/12) (lot 1 de
[#4](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/4)). Les tickets
laissent plusieurs points « à affiner » : le firmware a dû trancher pour
fonctionner, mais **ce ne sont pas des décisions produit**. Chaque choix est
isolé dans le code pour pouvoir changer sans effet de bord ; la colonne « Où »
indique l'endroit.

## Décisions de JB appliquées

| Sujet | Règle | Où |
|---|---|---|
| Couleur du cercle selon la consommation (#12, décision du ticket) | Par fenêtre, indépendamment : jaune à partir de 80 % utilisés, rouge à partir de 95 % ; gris si la donnée manque. Approuvé pour les premiers essais. | `core/view_model.h` `kWarningPercent`, `kCriticalPercent` ; couleurs dans `ui/theme.h` |

## Choix à valider par le PO

| # | Sujet (ticket) | Choix retenu | Pourquoi | Où |
|---|---|---|---|---|
| D1 | Granularité du gris (#12, #4) | **Par fenêtre** : chaque fenêtre est grisée indépendamment ; l'autre reste affichée. | Le plus d'information utile sans jamais montrer une valeur absente. | `core/view_model.cpp` `build_window` |
| D2 | Disparition d'un indicateur dans une mise à jour partielle (#4) | **Instantané complet** : un message `quota` remplace tout ; une fenêtre absente devient grisée. | Garder l'ancienne valeur la ferait passer pour actuelle. | `core/beacon_state.cpp` `on_message` |
| D3 | Unité de la valeur (#12) | **Part utilisée**, 0 à 1, affichée en pour-cent avec « utilisé ». Pas de plafond (108 % possible). | Sens explicite à l'écran ; l'unité réelle reste à confirmer au lot 3 (#14). | `docs/protocole.md`, `core/view_model.cpp` |
| D4 | Décompte du reset (#12) | L'hôte envoie `reset_in_s` (relatif) ; le Beacon décompte à la minute. | Pas besoin de synchroniser l'horloge du Beacon (sa RTC n'est pas réglée). | `core/beacon_state.cpp` `WindowState` |
| D5 | Reset passé sans nouveau message | Fenêtre grisée, « reset atteint ». | La valeur décrit une période terminée. | `core/view_model.cpp` `build_window` |
| D6 | Identification des fixtures (#12) | Champ `test` ; un `test` mal formé compte comme vrai ; bandeau « données de test ». | Une fixture ne doit jamais passer pour du réel. | `core/protocol.cpp` `parse_quota` |
| D7 | Délai de détection de perte de liaison (#11) | **30 s** sans ligne valide ; l'hôte émet au moins toutes les 10 s. | Décision JB : 60 s était trop long à constater. | `core/beacon_state.h` `kLinkTimeoutMs` |
| D8 | Premier démarrage (#11) | Même écran que la perte de liaison : « Déconnecté — Aucune information reçue ». | Pas de différence utile pour l'utilisateur. | `core/view_model.cpp` `build_view` |
| D9 | Ancien format `q5h`/`qweek`/`reset` | Ignoré et signalé dans les logs ; pas de compatibilité. | Le lot 2 (#13) émettra le nouveau format ; deux formats doubleraient le code et les tests. | `core/protocol.cpp` `parse_message` |
| D10 | Couleur normale sous 80 % (#12 : « à définir ») | Couleur de la fenêtre : vert pour 5 h, bleu pour 7 jours. | Couleurs déjà en place ; elles distinguent les deux anneaux. | `ui/theme.h` `kFiveHour`, `kSevenDay` |
| D11 | Valeur comparée aux seuils | Le pourcentage **affiché**, arrondi (0,795 → « 80 % » → jaune). | Le chiffre lu et la couleur ne se contredisent jamais. | `core/view_model.cpp` `build_window` |
| D12 | Ce qui change de couleur | **L'anneau seulement** ; la légende garde la couleur de sa fenêtre. | La décision parle du cercle ; la légende sert à relier texte et anneau. | `ui/screen.cpp` `arc_color` |
| D13 | Couleur du bandeau « données de test » | Gris clair (il était orange). | Ne pas ressembler au jaune du seuil 80 %. | `ui/theme.h` `kTestBadge` |

## Retiré pour l'instant

- **Alertes de session** (`alert`, `clear`, `{"t":"ack"}`) : hors du périmètre
  actuel. Le firmware ignore ces clés. Elles reviendront avec les US d'alertes
  (#8, #9, #10).
- **Autres outils et fournisseurs** : seul Claude est géré. L'ajout d'un
  fournisseur (Copilot, #5) est prévu dans le modèle : voir
  [architecture.md](architecture.md#ajouter-un-fournisseur).

## Pas encore traité

- **Quota temporairement indisponible (#7)** : l'hôte n'a pas encore de moyen
  de dire « la récupération a échoué ». Le Beacon garde la date de réception
  de chaque instantané (`WindowState::receivedAtMs`), ce qui permettra
  d'afficher l'âge de la dernière valeur réussie.
- **Alternance Claude / Copilot au toucher (#6)** : la vue est construite pour
  un fournisseur à la fois ; le choix se fera dans `build_view`.
- **Cadence d'actualisation (#4, #14)** : elle est décidée par l'hôte. Le
  Beacon affiche ce qu'il reçoit, quelle que soit la cadence.
