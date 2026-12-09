# Protocole serveur ↔ afficheurs (v1)

Ce document suffit pour écrire un afficheur sans lire le code du serveur. Les exemples de `examples/` font partie de la spécification : le serveur les vérifie dans ses tests (`server/internal/protocol`), et `displays/common/` les lira dans les siens.

Principe : **le serveur décide, l'afficheur dessine**. Le serveur envoie un instantané complet de ce qu'il faut montrer, conclusions comprises (niveaux, textes français déjà formatés, durées, ordre) ; l'afficheur ne recopie aucune règle, ne garde aucun historique, et ne renvoie que deux gestes : une décision et un acquittement.

## Liaison

- Un message = un objet JSON avec un champ `"type"`, sur **une ligne** terminée par `\n` (USB série en v1 ; un transport Wi-Fi ou BLE gardera les mêmes messages).
- Texte en UTF-8. Le serveur n'échappe pas `<`, `>` ni `&`.
- Taille maximale : **16 Kio** par message du serveur (saut de ligne compris), **1 Kio** par message d'un afficheur. Le serveur réduit l'instantané pour qu'il tienne (voir [Limites](#limites)) ; il ignore un message d'afficheur plus long.
- **Lecture tolérante** des deux côtés : un champ inconnu est ignoré (un firmware ou un serveur plus récent peut en ajouter sans changer de version) ; un message de type inconnu est ignoré sans couper la liaison. Un champ obligatoire absent ou faux rend le message invalide : il est ignoré.
- Pas de rétrocompatibilité avec le protocole v5 de l'ancien système (`v1.4.0`).

## Séquence

```mermaid
sequenceDiagram
    participant A as Afficheur
    participant S as Serveur
    Note over A,S: le serveur n'écrit rien sur un port avant un hello reconnu
    A->>S: hello (modèle, firmware, protocole, capacités)
    alt protocole différent
        S->>A: error (texte à afficher)
        Note over S: plus rien sur ce port
    else accepté
        S->>A: snapshot (seq 1, rien ne sonne)
        loop à chaque changement, et toutes les 10 s
            S->>A: snapshot (seq n+1)
        end
        loop toutes les 10 s
            A->>S: ping
        end
        A->>S: decision (allow_once / deny)
        S->>A: result (ok, ou pourquoi pas)
        S->>A: snapshot (la demande a disparu)
        A->>S: dismiss
        S->>A: result
        S->>A: snapshot (la notification a disparu)
    end
```

- **Battement** : sans changement, le serveur renvoie l'instantané toutes les **10 s** ; l'afficheur envoie `ping` au même rythme.
- **Perte de liaison** : sans message valide pendant **30 s**, l'afficheur montre « Déconnecté » et **oublie tout** (sessions, demandes, notifications) ; le serveur, de son côté, considère l'afficheur parti (carte figée, câble débranché). À la reconnexion, l'afficheur renvoie `hello`.
- Un nouveau `hello` sur une liaison ouverte la recommence : `seq` repart à 1, rien ne sonne.
- **Jamais d'autorisation implicite** : liaison perdue, `result` non reçu, serveur arrêté ne valent jamais autorisation. Une demande non décidée revient au dialogue normal de l'outil à son délai.

## Messages de l'afficheur

### `hello`

Premier message, à chaque connexion. Exemples : [`examples/hello-round-s3.json`](examples/hello-round-s3.json), [`examples/hello-crowpanel-p4.json`](examples/hello-crowpanel-p4.json).

| Champ | Type | Sens |
| --- | --- | --- |
| `protocol` | entier | version du protocole, `1` ; autre valeur : le serveur répond `error` |
| `model` | texte | `round-s3`, `crowpanel-p4`, ou le nom d'un autre écran |
| `firmware` | texte | version du firmware (« 1.2.0 ») ; le serveur signale un écart avec celle qu'il attend |
| `capabilities.can_reply` | booléen | l'écran a des boutons Autoriser / Refuser |
| `capabilities.max_sessions` | entier ≥ 0 | cartes de session montrées (au plus 12) |
| `capabilities.max_requests` | entier ≥ 0 | demandes en attente montrées (au plus 8) |
| `capabilities.max_notifications` | entier ≥ 0 | notifications envoyées (au plus 8) |
| `capabilities.sounds` | booléen | l'écran sonne : le serveur dit quand (`sound`) |
| `capabilities.charset` | texte | `utf-8`, ou `latin-1` : le serveur remplace alors tout caractère hors ASCII et Latin-1 par `?` |

Une capacité au-delà de sa limite haute est ramenée à celle-ci. Capacités de référence des deux écrans : celles des exemples (le rond ne montre que les notifications, sans répondre ; le CrowPanel montre tout et répond).

### `decision`

Réponse à une permission, seulement si `can_reply` et si la demande en propose (`answers` non vide). Exemples : [`examples/decision-allow.json`](examples/decision-allow.json), [`examples/decision-deny.json`](examples/decision-deny.json).

| Champ | Type | Sens |
| --- | --- | --- |
| `request_id` | texte | `id` de la demande, tel que reçu |
| `answer` | texte | `allow_once` ou `deny` ; « toujours autoriser » n'existe pas |

Pas de message joint au refus : un afficheur n'a pas de clavier (la page de suivi, elle, en propose un). La première décision gagne, d'où qu'elle vienne (afficheur, page, outil lui-même).

### `dismiss`

Acquitte une notification (appui sur le rond, bouton du CrowPanel). Exemple : [`examples/dismiss.json`](examples/dismiss.json).

| Champ | Type | Sens |
| --- | --- | --- |
| `notification_id` | texte | `id` de la notification, tel que reçu |

Une fin (terminé, échec) acquittée disparaît. Une permission ou une question acquittée disparaît des afficheurs **sans être refusée** : la demande reste ouverte, sur le PC et dans la page, jusqu'à sa réponse ou son délai.

### `ping`

Battement, sans autre champ. Exemple : [`examples/ping.json`](examples/ping.json).

## Messages du serveur

### `snapshot`

Tout ce que l'afficheur doit montrer. Il remplace entièrement le précédent : ce qui n'y est plus a disparu (décidé, retiré ailleurs, acquitté). Exemples, construits par le serveur à partir du même état : [`examples/snapshot-round-s3.json`](examples/snapshot-round-s3.json) (rond : notifications seulement, Latin-1), [`examples/snapshot-crowpanel-p4.json`](examples/snapshot-crowpanel-p4.json) (CrowPanel : tout, avec les réponses), [`examples/snapshot-empty.json`](examples/snapshot-empty.json) (rien en cours, quotas pas encore mesurés).

| Champ | Sens |
| --- | --- |
| `seq` | numéro de l'instantané sur la liaison, de 1 en 1 |
| `server` | version du serveur |
| `paused` | pause : aucune décision acceptée (les boutons peuvent se griser) |
| `message` | texte plein écran du serveur (firmware à mettre à jour…) ; vide : aucun |
| `sound` | sorte de la notification la plus urgente apparue depuis l'instantané précédent, à faire sonner **une fois** ; vide : rien. Toujours vide sans `sounds`, et au premier instantané d'une liaison |
| `quotas` | quotas par fournisseur : `claude`, `copilot`, puis les autres |
| `agents` | agents actifs par fournisseur (pastille du rond), même ordre |
| `sessions`, `sessions_more` | cartes de session, et combien n'ont pas été envoyées |
| `requests`, `requests_more` | demandes en attente, et combien n'ont pas été envoyées |
| `notifications`, `notifications_more` | file des notifications, acquittées exclues, et combien n'ont pas été envoyées |
| `more` | « +2 » : notifications derrière la première, sur toute la file ; vide s'il n'y en a pas |

Toutes les listes sont présentes, vides au besoin (`[]`, jamais `null`).

**Quota** (`quotas[]`) :

| Champ | Sens |
| --- | --- |
| `provider`, `name` | `claude` / « Claude » |
| `title`, `detail` | message qui remplace les valeurs quand elles ne sont pas lisibles (« En attente de données », « Jeton expiré » / « Ouvre Claude Code ») ; vides sinon |
| `windows[]` | fenêtres : `name` (`five_hour`, `seven_day`, `month`), `caption` (« Session 5 h »), `level`, `percent`, `arc` (longueur d'anneau, 0 à 100), `value` (« 62 % », « -- »), `reset` (« reset dans 1 h 30 »), `reset_in_s` (-1 : inconnu), `count` (« 2 371 / 6 000 », vide sans compteur) |
| `refresh` | bas d'écran : « Maj : 7 min », « il y a 25 min · Maj : 3 min » ; vide : rien |
| `age_s`, `next_in_s` | âge de la mesure, secondes avant la suivante ; -1 : inconnus |
| `stale`, `test` | mesure ancienne (plus de 20 min) ; données de test |

Niveaux (`level`), dans cet ordre de priorité : `absent` (donnée manquante, jamais 0 %), `expired` (réinitialisation passée), `stale`, puis sur le pourcentage arrondi `critical` (≥ 95), `warning` (≥ 80), `normal`. L'afficheur choisit ses couleurs selon le niveau ; il peut décompter `reset_in_s` et `next_in_s` seul entre deux instantanés.

**Agent** (`agents[]`) : `provider`, `name`, `count` (sessions qui travaillent ou attendent une réponse), `badge` (« 3 », « 99+ », vide à zéro).

**Session** (`sessions[]`), qui attend d'abord, puis qui travaille, puis les fins, la plus ancienne d'abord à rang égal (les cartes ne sautent pas de place à chaque mise à jour) :

| Champ | Sens |
| --- | --- |
| `id`, `tool` | identifiant ; outil (`claude-code`, `opencode`) pour le logo |
| `label` | « Claude · Desktop », « Claude · Terminal », « opencode » |
| `provider` | fournisseur du modèle (`claude`, `copilot`) ; vide : aucun |
| `project`, `title`, `name` | dossier, titre, et « projet · titre » |
| `model`, `branch` | modèle, branche git |
| `state`, `state_label` | `running` « Travaille », `waiting` « Attend une réponse », `done` « Au repos », `failed` « En échec » |
| `autonomous` | personne devant la session (`claude -p`) |
| `context` | « 84 846 tokens » ; vide : inconnu |
| `duration`, `duration_s` | depuis le début : « 1 h 05 » ; -1 : inconnue |

**Demande** (`requests[]`), dans l'ordre d'apparition :

| Champ | Sens |
| --- | --- |
| `id`, `session_id` | à renvoyer dans `decision` ; session concernée |
| `kind`, `title` | `permission` « Autorisation demandée », `question` « Question posée » |
| `session`, `label` | nom de la session, outil et origine |
| `text`, `description` | commande exacte ou question ; ce que l'agent en dit |
| `answers` | réponses que **cet** afficheur peut envoyer (`allow_once`, `deny`) ; vide : montrer seulement (question, outil qui ne sait pas répondre, écran sans boutons) |
| `since_text`, `since_s` | « depuis 3 min » |
| `remaining_s` | secondes avant que le serveur rende la main à l'outil, sans décision |

**Notification** (`notifications[]`), la plus urgente d'abord : permission > question > échec > terminé, puis la plus ancienne :

| Champ | Sens |
| --- | --- |
| `id` | à renvoyer dans `dismiss` |
| `seq` | numéro croissant, jamais réutilisé |
| `kind`, `title` | `permission`, `question`, `failed` « Échec », `done` « Terminé » |
| `session`, `project`, `label`, `tool`, `provider` | de quelle session elle vient ; `provider` dit sur quelle page du rond elle appartient |
| `request_id` | demande liée ; vide pour une fin |
| `since_text`, `since_s` | « depuis 3 min » pour ce qui attend, « il y a 5 min » pour une fin |
| `new` | apparue depuis l'instantané précédent |

Les textes changent avec le temps (« depuis 3 min ») : l'instantané suivant, au plus tard 10 s après, les met à jour.

### `result`

Suite d'une `decision` ou d'un `dismiss`. L'état qui en découle arrive par l'instantané suivant ; `result` sert à dire pourquoi un geste n'a rien fait. Exemples : [`examples/result-ok.json`](examples/result-ok.json), [`examples/result-paused.json`](examples/result-paused.json).

| Champ | Sens |
| --- | --- |
| `for` | `decision` ou `dismiss` |
| `id` | `request_id` ou `notification_id` du geste |
| `ok` | le geste a pris effet |
| `text` | vide si `ok` ; sinon pourquoi, prêt à afficher (« En pause : aucune décision acceptée », « Demande inconnue ou déjà retirée ») |

### `error`

Poignée de main refusée (version du protocole). Le serveur n'envoie plus rien sur ce port ensuite ; l'afficheur montre `text` en plein écran. Exemple : [`examples/error-protocol.json`](examples/error-protocol.json).

## Limites

| | Valeur |
| --- | --- |
| Message du serveur | 16 Kio, saut de ligne compris |
| Message d'un afficheur | 1 Kio |
| Battement | 10 s dans chaque sens |
| Perte de liaison | 30 s sans message valide |
| Cartes de session, demandes, notifications | 12, 8, 8 au plus, selon les capacités |
| Textes, en caractères, « … » compris | nom de session et titre 80 ; projet, libellé, modèle, légendes 40 ; branche 60 ; commande ou question 400 ; description 200 ; message plein écran 200 |

Les caractères de contrôle (sauts de ligne compris) deviennent des espaces. Si un instantané dépasse malgré tout 16 Kio, le serveur retire la dernière session, puis la dernière demande, puis la dernière notification, en les comptant dans les champs `…_more` ; les quotas et les agents restent toujours.

## Côté serveur

`server/internal/protocol` : types des messages (`Hello`, `Decision`, `Dismiss`, `Ping`, `Snapshot`, `Result`, `Error`), `Decode` (lecture tolérante des messages d'afficheur), `Encode`, et `Stream`, qui construit les instantanés successifs d'une liaison selon les capacités annoncées. La page de suivi montre dans son onglet Statut l'instantané que recevrait chacun des deux écrans ; `GET /api/instantane?modele=round-s3` le donne en JSON. La liaison USB elle-même (détection, `hello`, envoi, réception) arrive en S19.

Réécrire les exemples d'instantanés après un changement voulu : `cd server && go test ./internal/protocol -update`, puis relire le diff (ils sont la spécification).
