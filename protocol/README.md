# Protocole serveur ↔ afficheurs (v1)

Ce document suffit pour écrire un afficheur sans lire le code du serveur. Les exemples de `examples/` font partie de la spécification : le serveur les vérifie dans ses tests (`server/internal/protocol`), et `displays/common/` dans les siens (C++ commun aux écrans).

Principe : **le serveur décide, l'afficheur dessine**. Le serveur envoie un instantané complet de ce qu'il faut montrer, conclusions comprises (niveaux, textes français déjà formatés, durées, ordre) ; l'afficheur ne recopie aucune règle, ne garde aucun historique, et ne renvoie que deux gestes : une décision et un acquittement.

Le serveur ne coupe pas selon le modèle : **chaque écran a sa fiche** côté serveur, créée à son premier `hello`, où l'on choisit les **rubriques** à lui envoyer. Le serveur les envoie **entières, triées par priorité**, sans dépasser la **taille maximale** que l'écran annonce ; l'écran affiche ce qu'il peut et tronque les textes à sa police. Un nouvel écran ne demande aucun code serveur : il se présente, sa fiche apparaît.

## Liaison

- Un message = un objet JSON avec un champ `"type"`, sur **une ligne** terminée par `\n` (USB série en v1 ; un transport Wi-Fi ou BLE gardera les mêmes messages).
- Texte en **UTF-8 complet** (émojis compris). Le serveur n'échappe pas `<`, `>` ni `&`. Le firmware remplace lui-même ce que sa police ne sait pas dessiner.
- Taille maximale d'un message du serveur : celle que l'afficheur annonce (`max_bytes`, saut de ligne compris, voir [Réduction](#réduction-à-la-taille-maximale)) ; **1 Kio** par message d'un afficheur, au-delà le serveur l'ignore.
- **Lecture tolérante** des deux côtés : un champ inconnu est ignoré (un firmware ou un serveur plus récent peut en ajouter sans changer de version) ; un message de type inconnu est ignoré sans couper la liaison. Un champ obligatoire absent ou faux rend le message invalide : il est ignoré.
- Pas de rétrocompatibilité avec le protocole v5 de l'ancien système (`v1.4.0`).

## Séquence

```mermaid
sequenceDiagram
    participant A as Afficheur
    participant S as Serveur
    Note over A,S: le serveur n'écrit rien sur un port avant un hello reconnu
    loop toutes les 2 s, tant que le serveur ne répond pas (et de nouveau dès 12 s sans message du serveur)
        A->>S: hello (id, modèle, firmware, rubriques, taille maximale)
    end
    Note over S: port fermé sans hello reconnu en 45 s
    alt protocole différent
        S->>A: error (texte à afficher)
        Note over S: plus rien sur ce port
    else accepté
        Note over S: fiche de l'écran créée au premier hello de cet id
        S->>A: snapshot (seq 1, rubriques de la fiche, rien ne sonne)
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
- **Reprise des `hello`** : dès **12 s** sans message du serveur, l'afficheur recommence ses `hello` toutes les **2 s**, sans attendre la perte de liaison ni rien effacer : un serveur redémarré, ou un port rouvert (Libérer puis Reprendre dans la page, nouvel essai après une carte figée), ne lit rien avant un `hello` et ferme le port s'il n'en reçoit pas en **45 s**. Un `snapshot` reçu arrête la répétition.
- **Perte de liaison** : sans message valide pendant **30 s**, l'afficheur montre « Déconnecté » et **oublie tout** (sessions, demandes, notifications) ; le serveur, de son côté, considère l'afficheur parti (carte figée, câble débranché). L'afficheur continue ses `hello` toutes les 2 s jusqu'à la reconnexion.
- Un nouveau `hello` sur une liaison ouverte la recommence : `seq` repart à 1, rien ne sonne.
- **Jamais d'autorisation implicite** : liaison perdue, `result` non reçu, serveur arrêté ne valent jamais autorisation. Une demande non décidée revient au dialogue normal de l'outil à son délai.

## Messages de l'afficheur

### `hello`

Premier message, à chaque connexion, répété toutes les 2 s tant que le serveur ne s'est pas manifesté, et de nouveau dès 12 s sans message du serveur (le serveur ne lit qu'à ce moment-là, il n'écrit rien avant, et ferme le port sans `hello` en 45 s). Exemples : [`examples/hello-round-s3.json`](examples/hello-round-s3.json) (rond : quotas, agents, notifications, demandes et sessions pour sa page Agents, sans boutons), [`examples/hello-crowpanel-p4.json`](examples/hello-crowpanel-p4.json) (CrowPanel : tout, avec boutons, 32 Kio).

| Champ | Type | Sens |
| --- | --- | --- |
| `protocol` | entier | version du protocole, `1` ; autre valeur : le serveur répond `error` |
| `id` | texte, 1 à 64 caractères parmi `A-Z a-z 0-9 . _ -` | identifiant **unique** de l'unité, stable d'un démarrage à l'autre (ex. `rond-3c84a1f0`, tiré de l'adresse MAC de l'ESP32) ; clé de sa fiche côté serveur |
| `model` | texte | `round-s3`, `crowpanel-p4`, ou le nom de tout autre écran |
| `firmware` | texte | version du firmware (« 1.2.0 »), montrée dans la page de suivi |
| `can_reply` | booléen | l'écran a des boutons Autoriser / Refuser |
| `sounds` | booléen | l'écran sonne : le serveur dit quand (`sound`) |
| `sections` | liste de textes | rubriques que le firmware **sait** afficher, parmi le [catalogue](#rubriques) ; une rubrique inconnue est ignorée, `session_details` aussi (c'est un réglage du serveur) |
| `max_bytes` | entier | taille maximale d'un message du serveur que l'écran accepte, saut de ligne compris ; ramenée entre **4 096** et **262 144** ; absente ou **0** : **16 384** (voir [débit](#débit-du-lien-série)) |

`protocol`, `id`, `model` et `firmware` sont obligatoires : sans eux, ou avec un `id` mal formé, le `hello` est ignoré comme tout message invalide.

### `decision`

Réponse à une permission. Exemples : [`examples/decision-allow.json`](examples/decision-allow.json), [`examples/decision-deny.json`](examples/decision-deny.json).

| Champ | Type | Sens |
| --- | --- | --- |
| `request_id` | texte | `id` de la demande, tel que reçu |
| `answer` | texte | `allow_once` ou `deny` ; « toujours autoriser » n'existe pas |

Le serveur n'accepte une décision **que** si l'écran a annoncé `can_reply`, que la rubrique `requests` lui est envoyée, et que la demande figurait dans le **dernier instantané envoyé à cet écran** avec cette réponse dans `answers` ; sinon `result` refusé, rien n'est décidé. Pas de message joint au refus : un afficheur n'a pas de clavier (la page de suivi, elle, en propose un). La première décision gagne, d'où qu'elle vienne (afficheur, page, outil lui-même) ; en pause, aucune n'est acceptée.

### `dismiss`

Acquitte une notification (appui sur le rond, bouton du CrowPanel), seulement une notification du dernier instantané envoyé à cet écran. Exemple : [`examples/dismiss.json`](examples/dismiss.json).

| Champ | Type | Sens |
| --- | --- | --- |
| `notification_id` | texte | `id` de la notification, tel que reçu |

Une fin (terminé, échec) acquittée disparaît. Une permission ou une question acquittée disparaît des afficheurs **sans être refusée** : la demande reste ouverte, sur le PC et dans la page, jusqu'à sa réponse ou son délai.

### `focus`

Ouvre le détail d'une session sur cet écran (S35), ou le ferme. Exemples : [`examples/focus.json`](examples/focus.json) (ouvre), [`examples/focus-close.json`](examples/focus-close.json) (ferme).

| Champ | Type | Sens |
| --- | --- | --- |
| `session_id` | texte | `id` d'une session de l'instantané ; vide : fermer. 256 octets au plus, sans caractère de contrôle |

Ignoré avant le `hello` et si la rubrique `session_focus` n'est pas envoyée à cet écran. Une seule session à la fois : un nouveau `focus` remplace le précédent. Le serveur oublie le focus à la perte de liaison et à chaque `hello` : l'écran le renvoie après chaque `hello` s'il a encore un détail ouvert. Le détail n'est demandé à l'outil que tant qu'un focus est posé.

### `ping`

Battement, sans autre champ. Exemple : [`examples/ping.json`](examples/ping.json).

## Rubriques

Le catalogue est côté serveur : y ajouter une rubrique est du code serveur ; ajouter un écran n'en demande pas. Une rubrique est **envoyée** quand elle est **cochée dans la fiche** de l'écran **et** annoncée dans son `hello`. À la création de la fiche (premier `hello` de cet `id`), tout ce que l'écran annonce est coché, plus `session_details` quand il est proposé.

| Rubrique | Ce qu'elle remplit dans l'instantané |
| --- | --- |
| `quotas` | `quotas` |
| `quota_history` | `history` de chaque fenêtre de quota (courbe des 24 h), avec `quotas` ; aucun écran ne la demande depuis S32 (les courbes se voient sur la page web du serveur) |
| `agents` | `agents` (pastilles, mascottes) |
| `tools` | `tools` (onglets du CrowPanel) |
| `notifications` | `notifications`, `notifications_more`, `more`, et `sound` |
| `requests` | `requests`, `requests_more` |
| `sessions` | `sessions`, `sessions_more`, sans détails : `id`, `tool`, `label`, `provider`, `via`, `state`, `state_label`, `autonomous`, `duration`, `duration_s` |
| `session_focus` | `focus`, le détail de la session ouverte par l'écran (message `focus`) ; absent tant qu'aucun focus n'est posé. Une fiche existante ne la coche pas d'office : la cocher dans l'onglet Afficheurs |
| `session_details` | ajoute aux sessions `project`, `title`, `name`, `model`, `branch`, `context`, `context_percent`, et aux demandes et notifications `session` et `project` (vides sinon). **Réglage du serveur seulement** : le firmware ne l'annonce pas ; proposé dès que l'écran annonce `sessions`, `requests` ou `notifications` ; on le décoche pour un écran visible par d'autres |

`seq`, `server`, `paused`, `message` et `clock_s` sont toujours envoyés. Une rubrique non envoyée garde ses listes vides (`[]`) et ses compteurs à 0.

## Messages du serveur

### `snapshot`

Tout ce que l'afficheur doit montrer. Il remplace entièrement le précédent : ce qui n'y est plus a disparu (décidé, retiré ailleurs, acquitté). Exemples, construits par le serveur à partir du même état, pour les fiches neuves des deux exemples de `hello` : [`examples/snapshot-round-s3.json`](examples/snapshot-round-s3.json) (rond : quotas, agents, notifications, demandes et sessions avec les détails de session, sans réponses), [`examples/snapshot-crowpanel-p4.json`](examples/snapshot-crowpanel-p4.json) (CrowPanel : toutes les rubriques, avec les réponses), [`examples/snapshot-empty.json`](examples/snapshot-empty.json) (rien en cours, quotas pas encore mesurés).

| Champ | Sens |
| --- | --- |
| `seq` | numéro de l'instantané sur la liaison, de 1 en 1 |
| `server` | version du serveur |
| `paused` | pause : aucune décision acceptée (les boutons peuvent se griser) |
| `message` | texte plein écran du serveur (firmware à mettre à jour…) ; vide : aucun |
| `clock_s` | heure locale du serveur au moment de l'instantané, en secondes depuis minuit (22:41:07 → 81667) ; l'afficheur la fait avancer seul entre deux instantanés (horloge des onglets et de l'économiseur du CrowPanel) ; -1 : inconnue |
| `sound` | sorte de la notification la plus urgente apparue depuis l'instantané précédent, à faire sonner **une fois** ; vide : rien. Toujours vide sans `sounds`, sans la rubrique `notifications`, quand le son de l'écran est coupé sur sa fiche côté serveur, et au premier instantané d'une liaison |
| `quotas` | quotas par fournisseur : `claude`, `copilot`, puis les autres |
| `agents` | agents actifs par fournisseur (pastille du rond, mascottes), même ordre |
| `tools` | outils suivis (onglets du CrowPanel) : `claude-code`, `opencode`, puis les autres par nom |
| `sessions`, `sessions_more` | cartes de session, et combien ont été retirées pour tenir dans la taille maximale |
| `requests`, `requests_more` | demandes en attente, et combien ont été retirées |
| `notifications`, `notifications_more` | file des notifications, acquittées exclues, et combien ont été retirées |
| `more` | « +2 » : notifications derrière la première, sur toute la file ; vide s'il n'y en a pas |

Toutes les listes sont présentes, vides au besoin (`[]`, jamais `null`).

**Quota** (`quotas[]`) :

| Champ | Sens |
| --- | --- |
| `provider`, `name` | `claude` / « Claude » |
| `title`, `detail` | `title` : message qui remplace les valeurs quand elles ne sont pas lisibles (« En attente de données », « Jeton expiré »), `detail` son conseil (« Lance claude dans un terminal »). `detail` sans `title` : avertissement à montrer à côté des valeurs, qui restent celles de la dernière mesure (« Jeton expiré · lance claude » : le jeton de Claude a expiré, plus de nouvelle mesure ; `refresh` donne alors l'âge de la mesure, « il y a 17 min »). Vides sinon |
| `windows[]` | fenêtres : `name` (`five_hour`, `seven_day`, `month`), `caption` (« Session 5 h »), `level`, `percent`, `arc` (longueur d'anneau, 0 à 100), `value` (« 62 % », « -- »), `reset` (« reset dans 1 h 30 »), `reset_in_s` (-1 : inconnu), `count` (« 2 371 / 6 000 », vide sans compteur), `history` (rubrique `quota_history` : 20 pourcentages arrondis de la plus ancienne à la plus récente, une case de 72 min chacune sur les 24 h qui finissent à l'instantané, la dernière mesure de la case, -1 sans mesure ; `[]` sans la rubrique) |
| `refresh` | bas d'écran : « Maj : 7 min », « il y a 25 min · Maj : 3 min » ; vide : rien |
| `age_s`, `next_in_s` | âge de la mesure, secondes avant la suivante ; -1 : inconnus |
| `stale`, `test` | mesure ancienne (plus de 20 min) ; données de test |

Niveaux (`level`), dans cet ordre de priorité : `absent` (donnée manquante, jamais 0 %), `expired` (réinitialisation passée), `stale`, puis sur le pourcentage arrondi `critical` (≥ 95), `warning` (≥ 80), `normal`. L'afficheur choisit ses couleurs selon le niveau ; il peut décompter `reset_in_s` et `next_in_s` seul entre deux instantanés.

**Agent** (`agents[]`) : `provider`, `name`, `count` (sessions qui travaillent ou attendent une réponse), `badge` (« 3 », « 99+ », vide à zéro), `running` et `waiting` (les mêmes, séparées : `count` = `running` + `waiting`), `activity` (`waiting` si au moins une attend, sinon `running` si au moins une travaille, sinon `idle` ; les écrans animent la mascotte du fournisseur d'après lui et les niveaux de ses quotas). Une session au repos, en échec ou sans fournisseur ne compte pas.

**Outil** (`tools[]`), un par outil dont une session est suivie ou dont la source tourne (une source arrêtée ou désactivée n'a pas d'onglet) : `tool` (`claude-code`), `name` (« Claude Code »), `providers` (fournisseurs dont la page de l'outil montre les quotas : ceux de ses sessions, Claude, Copilot puis les autres ; sans session, celui qu'il utilise par défaut : Claude pour Claude Code, Copilot pour opencode), `running`, `waiting`. Un écran qui ne connaît pas cette rubrique ne l'annonce pas et ne la reçoit pas.

**Session** (`sessions[]`), qui attend d'abord, puis qui travaille, puis les fins, la plus ancienne d'abord à rang égal (les cartes ne sautent pas de place à chaque mise à jour) :

| Champ | Sens |
| --- | --- |
| `id`, `tool` | identifiant ; outil (`claude-code`, `opencode`) pour le logo |
| `label` | « Claude · Desktop », « Claude · Terminal », « opencode » |
| `provider` | fournisseur du modèle (`claude`, `copilot`) ; vide : aucun |
| `project`, `title`, `name` | dossier, titre, et « projet · titre » (avec `session_details`) |
| `model`, `branch` | modèle, branche git (avec `session_details`) |
| `state`, `state_label` | `running` « Travaille », `waiting` « Attend une réponse », `done` « Au repos », `failed` « En échec » |
| `autonomous` | personne devant la session (`claude -p`) |
| `context` | « 84 846 tokens · 42 % » (sans pourcentage si la taille du contexte du modèle est inconnue) ; vide : inconnu, ou sans `session_details` |
| `context_percent` | part du contexte utilisée, en % arrondi (taille donnée par l'outil, sinon la table `context.windows` du serveur) ; -1 : inconnue, au-delà de 100 %, ou sans `session_details` |
| `duration`, `duration_s` | depuis le début : « 1 h 05 » ; -1 : inconnue |
| `via` | « via Copilot » quand la session passe par un autre fournisseur que celui que son outil évoque ; vide sinon |
| `recent` | vrai pour une session au repos (`done`, `failed`) depuis moins de 10 min (fin de son dernier tour) : le CrowPanel la liste encore, en gris ; calculé par le serveur, ignoré par un écran qui ne le lit pas |

**Demande** (`requests[]`), dans l'ordre d'apparition :

| Champ | Sens |
| --- | --- |
| `id`, `session_id` | à renvoyer dans `decision` ; session concernée |
| `kind`, `title` | `permission` « Autorisation demandée », `question` « Question posée » |
| `session`, `project` | nom et dossier de la session (avec `session_details`) |
| `label` | outil et origine |
| `text`, `description` | commande exacte ou question ; ce que l'agent en dit |
| `answers` | réponses que **cet** afficheur peut envoyer (`allow_once`, `deny`) ; vide : montrer seulement (question, outil qui ne sait pas répondre, écran sans `can_reply`) |
| `since_text`, `since_s` | « depuis 3 min » |
| `remaining_s` | secondes avant que le serveur rende la main à l'outil, sans décision |

**Notification** (`notifications[]`), la plus urgente d'abord : permission > question > échec > terminé, puis la plus ancienne :

| Champ | Sens |
| --- | --- |
| `id` | à renvoyer dans `dismiss` |
| `seq` | numéro croissant, jamais réutilisé |
| `kind`, `title` | `permission`, `question`, `failed` « Échec », `done` « Terminé » |
| `session`, `project` | de quelle session elle vient (avec `session_details`) |
| `label`, `tool`, `provider` | outil et origine ; `provider` dit sur quelle page du rond elle appartient |
| `request_id` | demande liée ; vide pour une fin |
| `session_id` | session de la notification (`id` d'une session), pour en ouvrir le détail |
| `since_text`, `since_s` | « depuis 3 min » pour ce qui attend, « il y a 5 min » pour une fin |
| `new` | apparue depuis l'instantané précédent |

**Focus** (`focus`, rubrique `session_focus`), le détail de la session ouverte par l'écran, absent sans focus ; exemple : [`examples/snapshot-focus.json`](examples/snapshot-focus.json). Les listes ne sont jamais `null`.

| Champ | Sens |
| --- | --- |
| `session_id` | la session ouverte (celle du message `focus`) ; sa ligne `sessions[]` est toujours envoyée, sauf au tout dernier recours de la réduction (en-tête seul) |
| `available`, `reason` | faux : rien d'autre que `reason` (« chargement… », « session fermée », « pas de détail pour cette source », « détail indisponible », « trop grand ») |
| `mode`, `mode_alert` | mode de permission en clair (« plan », « éditions acceptées », « auto », « sans permission »), vide s'il n'y a rien à signaler ; `mode_alert` : à montrer en alerte |
| `prompt`, `said` | dernier prompt de l'utilisateur, dernière phrase de l'agent (300 caractères au plus) |
| `actions[]` | 8 dernières actions, de la plus ancienne à la plus récente : `tool`, `arg` (argument court), `status` (`running`, `ok`, `error`, `unknown` = jamais terminée dans une session au repos), `duration` (« 2,1 s », « 1:20 » d'une action finie), `since_s` (secondes écoulées d'une action en cours, que l'écran fait avancer ; -1 sinon) |
| `tasks` | `listed` (l'agent a une liste), `progress` (« 3/7 »), `items[]` (`text`, `status` : `todo`, `active`, `done` ; 10 au plus), `more` (tâches non envoyées) |
| `agents[]` | sous-agents en cours (4 au plus) : `description`, `kind`, `since_s` |
| `files` | `count` (fichiers touchés en tout), `items[]` (10 derniers pour Claude, 10 premiers de `/diff` pour opencode : `path` coupé par le début à 90 caractères, `change` « +12 −3 » ou vide) |

Le détail se rafraîchit au rythme de la liaison : un instantané part quand il change, au plus toutes les 2 s, et jamais en attendant l'outil (D82).

Les textes changent avec le temps (« depuis 3 min ») : l'instantané suivant, au plus tard 10 s après, les met à jour.

### `result`

Suite d'une `decision` ou d'un `dismiss`. L'état qui en découle arrive par l'instantané suivant ; `result` sert à dire pourquoi un geste n'a rien fait. Exemples : [`examples/result-ok.json`](examples/result-ok.json), [`examples/result-paused.json`](examples/result-paused.json).

| Champ | Sens |
| --- | --- |
| `for` | `decision` ou `dismiss` |
| `id` | `request_id` ou `notification_id` du geste |
| `ok` | le geste a pris effet |
| `text` | vide si `ok` ; sinon pourquoi, prêt à afficher (« En pause : aucune décision acceptée », « Cet écran ne peut pas répondre à cette demande ») |

### `error`

Poignée de main refusée : version du protocole différente, ou `id` déjà relié par un autre port (« Identifiant déjà relié par un autre port : … », deux écrans ne peuvent pas porter le même identifiant). Le serveur n'envoie plus rien sur ce port ensuite ; l'afficheur montre `text` en plein écran. Exemple : [`examples/error-protocol.json`](examples/error-protocol.json).

## Réduction à la taille maximale

Un instantané encodé ne dépasse **jamais** `max_bytes` (saut de ligne compris). S'il dépasse, le serveur retire d'abord les **courbes des quotas** (`history` vidé dans toutes les fenêtres, rubrique `quota_history`) ; si cela ne suffit pas, il retire, dans cet ordre, en comptant chaque élément retiré dans le champ `…_more` de sa liste :

0. le **focus** est réduit, sans être retiré : ses fichiers (`count` gardé), puis ses tâches au-delà de 3 (comptées dans `more`), puis ses actions au-delà des 2 dernières, puis `prompt` et `said` coupés à 60 caractères, puis les autres textes à 40 caractères et un seul sous-agent (D81) ;
1. les sessions au repos (`done`, `failed`), la plus ancienne d'abord, sauf celle du focus (jamais retirée) ;
2. les sessions actives (`running`, `waiting`), la plus ancienne d'abord, sauf celle du focus ;
2 bis. si cela ne suffit toujours pas, le focus est remplacé par `available: false`, `reason` « trop grand » (son `session_id` reste) : jamais une demande ne part pour lui ;
3. les demandes, la plus ancienne d'abord ;
4. les notifications, la moins prioritaire d'abord.

Les **quotas**, les **agents** et la **première notification** restent, et `more` compte toute la file, sauf au dernier recours décrit ci-après. Le serveur retire le moins possible : un élément de plus ne tiendrait pas. Si cela ne suffit pas encore (cas pathologique : beaucoup de fournisseurs, textes énormes), il raccourcit les textes de ce qui reste (« … ») ; en dernier recours seulement, les onglets (`tools`) puis les derniers quotas et agents partent, un par un, et si cela ne suffit toujours pas il n'envoie plus que l'en-tête (`type`, `seq`, `paused`, `clock_s`, listes vides, les `…_more` comptant les éléments retirés, `server`, `message`, `more` et `sound` vides) : quotas, agents et première notification compris, plus rien n'est alors garanti.

`sound` et `new` sont calculés sur la file entière, avant la réduction : ils peuvent porter sur une notification retirée de l'instantané (comptée dans `notifications_more`). L'afficheur sonne quand même, et montre « +N » ; la notification apparaîtra quand la place le permettra, sans sonner de nouveau.

## Débit du lien série

Le port est réglé à **115 200 bauds** : sans effet sur l'USB natif de l'ESP32-S3 (rond), mais c'est le vrai débit du pont **CH340** du CrowPanel, soit environ **11,5 Ko/s** (10 bits par octet). Un instantané de 64 Kio y met près de **6 s**, et occupe donc le lien la moitié du temps au rythme du battement. Le serveur accorde à chaque écriture 2 s plus le temps de passer ses octets à ce débit (au-delà : carte figée) ; un écran derrière un pont série a intérêt à annoncer un `max_bytes` modeste (**32 768** pour le CrowPanel : moins de 3 s par instantané plein).

## Limites

| | Valeur |
| --- | --- |
| Message du serveur | `max_bytes` de l'écran, entre 4 096 et 262 144 octets (16 384 s'il ne dit rien), saut de ligne compris |
| Message d'un afficheur | 1 Kio |
| `id` | 1 à 64 caractères parmi `A-Z a-z 0-9 . _ -` |
| Battement | 10 s dans chaque sens |
| Perte de liaison | 30 s sans message valide |
| `hello` | toutes les 2 s tant que le serveur ne répond pas, et dès 12 s sans message du serveur ; le serveur l'attend 45 s après l'ouverture du port |
| Textes, en caractères, « … » compris | nom de session et titre 80 ; projet, libellé, modèle, légendes 40 ; branche 60 ; commande ou question 400 ; description 200 ; message plein écran 200 |

Ces longueurs sont un garde-fou de taille ; l'écran tronque ensuite à sa police. Les caractères de contrôle (sauts de ligne compris) deviennent des espaces.

## Côté afficheur

[`displays/common/`](../displays/common/) (C++17 sans dépendance, testé sur le Mac) lit et écrit ces messages (`protocol.h` : `decode`, `encode_hello`, `encode_decision`, `encode_dismiss`, `encode_ping`) et tient la liaison (`link.h` : rythme des `hello`, reprise à 12 s, `ping`, perte à 30 s, refus, gestes permis seulement, son une fois, comptes à rebours entre deux instantanés). Ses tests lisent les exemples de `examples/` : un champ d'instantané que le C++ ne lit pas les fait échouer. Le simulateur console (`./dev.sh sim`) s'en sert derrière un pty que le serveur ouvre comme une carte, et `./dev.sh scenario` joue le serveur devant un écran ; voir [`docs/afficheurs/commun.md`](../docs/afficheurs/commun.md).

## Côté serveur

`server/internal/protocol` : types des messages (`Hello`, `Decision`, `Dismiss`, `Ping`, `Snapshot`, `Result`, `Error`), `Decode` (lecture tolérante des messages d'afficheur ; `id` contrôlé, rubriques filtrées, `max_bytes` ramenée), `Encode`, le catalogue des rubriques (`Catalog`, `Offered` : ce qu'une fiche peut cocher pour un `hello`), et `Stream`, qui construit les instantanés successifs d'une liaison selon ses réglages (`Settings` : rubriques envoyées, taille maximale, réponses, sons) et garde le dernier envoyé (`Last`, pour contrôler les gestes). L'onglet Afficheurs de la page de suivi montre, pour chaque fiche, l'instantané que reçoit l'écran (`GET /api/instantane?ecran=<id>` le donne en JSON), et celui d'une fiche fictive « tout coché, 16 Kio » (`AllSettings`, `GET /api/instantane` sans paramètre). Les fiches sont dans `server/internal/displays` (`afficheurs.json`), la liaison USB elle-même (détection des ports, poignée de main, envoi, gestes contrôlés sur le dernier instantané envoyé, battement, perte, carte figée) dans `server/internal/link` ; voir `docs/serveur.md`.

Réécrire les exemples d'instantanés après un changement voulu : `cd server && go test ./internal/protocol -update`, puis relire le diff (ils sont la spécification).
