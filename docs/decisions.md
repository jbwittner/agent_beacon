# Décisions et points ouverts

Choix faits pendant l'implémentation de
[#12](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/12) et
[#13](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/13) (lots 1 et 2
de [#4](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/4)). Les tickets
laissent plusieurs points « à affiner » : le code a dû trancher pour
fonctionner, mais **ce ne sont pas des décisions produit**. Chaque choix est
isolé dans le code pour pouvoir changer sans effet de bord ; la colonne « Où »
indique l'endroit.

## Décisions de JB appliquées

| Sujet | Règle | Où |
|---|---|---|
| Couleur du cercle selon la consommation (#12, décision du ticket) | Par fenêtre, indépendamment : jaune à partir de 80 % utilisés, rouge à partir de 95 % ; gris si la donnée manque. Approuvé pour les premiers essais. | `core/view_model.h` `kWarningPercent`, `kCriticalPercent` ; couleurs dans `ui/theme.h` |
| Délai de perte de liaison (#11) | 30 s sans ligne valide ; l'hôte émet au moins toutes les 10 s. | `core/beacon_state.h` `kLinkTimeoutMs` ; `host/internal/link` `Defaults.Heartbeat` |
| Programme du PC (#13) | En Go, lancé à la main par une commande (`./dev.sh host`), pas installé comme service. | `host/`, `dev.sh` |
| Entrée des essais (#13) | Une API de test plutôt qu'un fichier, fermée par défaut, avec une collection Bruno. | `host/internal/api`, `host/bruno/` |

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
| D14 | Entrée PC du lot 2 (#13 : « entrée PC » à affiner) | Pas de source réelle avant #14. Des quotas **d'essai** s'injectent par une **API de test** HTTP locale (`PUT /v1/quota`), **fermée par défaut** (`-test-api`), avec une collection Bruno. | Choix JB : une API plutôt qu'un fichier. Fermée par défaut pour que rien ne s'expose sans le vouloir. | `host/internal/api`, `host/bruno/` ; `docs/hote.md` |
| D15 | Datation des mesures (#13 : retransmission ≠ fraîcheur) | Heures **absolues** dans l'instantané (`acquired_at`, `resets_at`) ; sans `acquired_at`, mesure datée de la réception ; `reset_in_s` recalculé à chaque émission. | Sans date de mesure, impossible de savoir si une valeur est ancienne. | `host/internal/quota/parse.go`, `host/internal/protocol` |
| D16 | Mesure trop ancienne côté hôte (#13, #7) | Au-delà de **5 min** (`-max-age`), message `quota` avec les deux fenêtres à `null` : le Beacon les grise « donnée absente ». | Le protocole v2 ne transporte pas l'âge ; garder la valeur affichée la ferait passer pour actuelle. Un protocole v3 avec l'âge permettrait un message dédié (#7). | `host/internal/protocol` `Message` |
| D17 | Cadence d'émission (#13) | Le message complet (`quota`, ou `{}` sans donnée) **toutes les 10 s**, plus un envoi immédiat (dans la seconde) sur nouvel instantané, passage à périmé ou `# pret` de la carte. | Chaque émission recalcule le reset et rattrape une ligne perdue ; `# pret` évite d'attendre 10 s après un redémarrage de la carte. | `host/internal/link` |
| D18 | Essais distingués du réel (#13) | Tout ce qui passe par l'API de test part avec `test: true`, quoi que dise la requête. | Un essai ne doit jamais passer pour le parcours réel. | `host/internal/quota/parse.go` `ParseTest` |
| D19 | Qui va chercher la donnée | Le **PC pousse** par USB ; la carte ne va rien chercher (ni par Wi-Fi, ni en interrogeant le PC). | Pas de secret Claude sur la carte (#14), liaison USB actée (#3), les alertes (#8, #9) viennent du PC ; le `# pret` de la carte suffit à demander un renvoi. | `docs/protocole.md` |
| D20 | Exposition de l'API de test | Boucle locale uniquement (adresse refusée sinon), en-tête `Host` vérifié, `PUT` seul pour déposer, corps ≤ 4 Ko. | Aucun autre ordinateur ni page web ne doit pouvoir changer ce qu'affiche le Beacon. | `host/internal/api` `localOnly`, `host/cmd/beacon-host` `serve` |

## Retiré pour l'instant

- **Alertes de session** (`alert`, `clear`, `{"t":"ack"}`) : hors du périmètre
  actuel. Le firmware ignore ces clés. Elles reviendront avec les US d'alertes
  (#8, #9, #10).
- **Autres outils et fournisseurs** : seul Claude est géré. L'ajout d'un
  fournisseur (Copilot, #5) est prévu dans le modèle : voir
  [architecture.md](architecture.md#ajouter-un-fournisseur).

## Pas encore traité

- **Quota temporairement indisponible (#7)** : l'hôte n'a pas encore de moyen
  de dire « la récupération a échoué ». En attendant, une mesure trop ancienne
  part avec ses fenêtres absentes (D16). Le Beacon garde la date de réception
  de chaque instantané (`WindowState::receivedAtMs`), ce qui permettra
  d'afficher l'âge de la dernière valeur réussie.
- **Lancement automatique de `beacon-host`** (LaunchAgent macOS, service
  systemd) : non fait, le programme se lance à la main.
- **Alternance Claude / Copilot au toucher (#6)** : la vue est construite pour
  un fournisseur à la fois ; le choix se fera dans `build_view`.
- **Cadence d'actualisation (#4, #14)** : elle est décidée par la source des
  quotas (#14). `beacon-host` émet toutes les 10 s quelle que soit la cadence
  de mesure ; le Beacon affiche ce qu'il reçoit.
