# Protocole série — version 5

Contrat entre l'ordinateur hôte (`beacon-host`, voir [hote.md](hote.md)) et
le Beacon. Toute évolution se fait ici d'abord, puis dans le code des deux
côtés et leurs tests : Beacon (`firmware/src/core/protocol.cpp`,
`test/test_protocol`) et hôte (`host/internal/protocol`).

Le PC pousse, le Beacon affiche : la carte ne demande jamais rien et ne
répond que par des logs.

## Transport

| | |
|---|---|
| Liaison | USB CDC (port série virtuel), 115 200 bauds |
| Trame | une ligne = un objet JSON, terminée par `\n` (`\r\n` accepté) |
| Taille | 1 535 octets maximum par ligne, sans le retour à la ligne ; une ligne plus longue est ignorée en entier |
| Encodage | UTF-8 |

## Déroulement

```mermaid
sequenceDiagram
    participant H as beacon-host (PC)
    participant B as Beacon
    H->>B: ouverture du port (la carte garde son état)
    B-->>H: #35; pret (protocole 5, firmware 46783bf4), si elle vient de démarrer
    Note over H: attend cette annonce 4 s au plus, puis émet quand même
    H->>B: une ligne par fournisseur, quota ou battement
    B-->>H: #35; ok pour chaque ligne comprise
    loop toutes les 10 s, et tout de suite à chaque changement
        H->>B: ligne de Claude
        H->>B: ligne de Copilot
    end
    Note over H: une session Claude Code demande une autorisation
    H->>B: ligne de Claude avec notif (seq 1791464230)
    Note over B: écran orange, deux bips
    Note over H: autorisation accordée sur le PC
    H->>B: ligne de Claude avec notif_clear (1791464230)
    Note over B: retour aux quotas
    Note over H: beacon-host arrêté
    Note over B: 30 s sans ligne valide
    B-->>H: #35; liaison perdue : quotas effaces
```

Après une coupure, l'hôte rouvre le port toutes les 2 s et recommence au
début. Une nouvelle annonce `# pret` (carte redémarrée par son bouton) lui
fait renvoyer l'état courant aussitôt.

## Hôte → Beacon

Un message est un objet JSON. Les clés inconnues sont ignorées : un hôte plus
récent que le firmware ne le casse pas.

### Quotas : `quota`

```json
{"quota":{
  "provider": "claude",
  "test": false,
  "age_s": 0,
  "next_in_s": 600,
  "five_hour": {"used": 0.62, "reset_in_s": 5400},
  "seven_day": {"used": 0.35, "reset_in_s": 302400}
}}
```

(Sur le fil, le message tient sur une seule ligne.)

| Champ | Type | Obligatoire | Sens |
|---|---|---|---|
| `provider` | chaîne | oui | fournisseur : `"claude"` ou `"copilot"` (voir [Copilot](#copilot--month)) ; autre valeur : `quota` ignoré, signalé |
| `test` | booléen | non (`false`) | `true` pour toute donnée de fixture : l'écran affiche « données de test ». D'un autre type : traité comme `true`, signalé |
| `status` | chaîne | non (absent) | l'hôte **ne peut pas lire** les quotas : l'écran affiche un état dédié à la place des quotas (voir [Quotas illisibles](#quotas-illisibles--status)) |
| `age_s` | nombre ≥ 0 | non (inconnu) | **âge de la mesure** au moment de l'émission. Au-delà de 20 min, le Beacon grise les valeurs et affiche leur âge |
| `next_in_s` | nombre ≥ 0 | non (inconnu) | secondes avant la **prochaine mesure** prévue par l'hôte, au moment de l'émission : minuteur en bas d'écran. `0` : mesure en cours |
| `five_hour` | objet ou `null` | non | Claude : fenêtre glissante de 5 heures |
| `seven_day` | objet ou `null` | non | Claude : fenêtre de 7 jours (« hebdomadaire ») |
| `month` | objet ou `null` | non | Copilot : crédits premium du mois |
| `….used` | nombre ≥ 0 | non | **part utilisée** du quota : `0.62` = 62 % utilisés. Peut dépasser `1.0` |
| `….reset_in_s` | nombre ≥ 0 | non | secondes restantes avant le reset de la fenêtre, **calculées au moment de l'émission** |
| `….count`, `….limit` | entiers | non | consommation en unités : `count` consommées sur `limit` incluses (`limit` > 0). Les deux ou rien |

Chaque fournisseur n'a que ses fenêtres : `five_hour` et `seven_day` pour
Claude, `month` pour Copilot. Les autres sont ignorées.

Règles :

1. **Un message `quota` est un instantané complet.** Il remplace tout ce que le
   Beacon savait du fournisseur. Une fenêtre absente, `null` ou sans `used`
   devient « donnée absente » à l'écran (grisée), même si un message
   précédent l'avait fournie. L'hôte ne doit donc jamais omettre une fenêtre
   qu'il connaît.
2. **Rien n'est inventé.** Une valeur invalide (négative, mauvais type) est
   traitée comme absente, et le Beacon le signale dans ses logs. Il n'y a pas
   de valeur par défaut : une donnée manquante n'est jamais affichée comme 0 %.
3. **Le compte à rebours est relatif.** `reset_in_s` évite de synchroniser les
   horloges : le Beacon décompte à partir de la réception. L'hôte recalcule la
   valeur à chaque émission : renvoyer un ancien message tel quel ferait
   passer une ancienne mesure pour fraîche.
4. **Reset dépassé.** Quand le compte à rebours atteint zéro sans nouveau
   message, la fenêtre est grisée (« reset atteint ») : la valeur reçue
   décrit une période terminée.
5. `reset_in_s`, `count` et `limit` sans `used` sont ignorés. Au-delà de
   32 jours (un mois en compte jusqu'à 31), `reset_in_s` est rejeté comme
   invalide. `count`/`limit` invalides (négatifs, non entiers, `limit` nul, un
   seul des deux, au-delà d'un milliard) sont ignorés et signalés : la part
   utilisée reste affichée.
6. **Âge et minuteur sont relatifs**, comme `reset_in_s` : le Beacon les fait
   avancer à partir de la réception. Absents, il n'affiche ni âge ni minuteur ;
   invalides (négatifs, mauvais type, au-delà de 32 jours), ils sont ignorés et
   signalés. Une mesure ancienne garde sa valeur, grisée et sans couleur de
   seuil, jusqu'au reset de sa fenêtre. Au-delà de 24 h (`-max-age`),
   `beacon-host` envoie les fenêtres à `null`, sans `age_s`.

### Quotas illisibles : `status`

Quand l'hôte ne peut pas lire les quotas d'un fournisseur tant que
l'utilisateur n'a pas agi (jeton expiré, refusé ou introuvable), ou ne les
mesure pas (fournisseur désactivé), il envoie un message `quota` avec
`status` et les fenêtres du fournisseur à `null` :

```json
{"quota":{"provider":"claude","test":false,"status":"token_expired","five_hour":null,"seven_day":null}}
{"quota":{"provider":"copilot","test":false,"status":"no_credentials","month":null}}
```

| `status` | Cause côté PC | Écran Claude | Écran Copilot |
|---|---|---|---|
| `token_expired` | jeton de Claude Code expiré ; Claude Code le renouvellera à sa prochaine utilisation | « En veille — Ouvre Claude Code » | (non émis) générique |
| `auth_refused` | le fournisseur refuse le jeton, même relu (Anthropic : 401 ou 403 ; GitHub : 401, 403 ou 404 sans accès Copilot) | « Accès Claude refusé — Reconnecte Claude Code » | « Accès Copilot refusé — Reconnecte OpenCode » |
| `no_credentials` | identifiants absents ou illisibles (Claude Code ; jeton Copilot d'OpenCode) | « Claude Code introuvable — Connecte-toi à Claude Code » | « Copilot introuvable — Connecte-toi dans OpenCode » |
| `disabled` | fournisseur désactivé dans la configuration de `beacon-host` (D52) : rien n'est mesuré | aucun écran : retiré de la rotation (voir ci-dessous) | idem |
| autre valeur | motif ajouté par un hôte plus récent | « Quotas indisponibles — Voir beacon-host sur le PC » | idem |

`disabled` n'est pas un blocage à résoudre : le Beacon **retire le
fournisseur de la rotation**. S'il était affiché, le suivant actif prend sa
place ; avec un seul fournisseur actif, ni points de page ni glissement. La
ligne porte toujours `agents`, `notif` et `notif_clear` du fournisseur, et
ses notifications s'affichent normalement. L'hôte ne désactive jamais tous
les fournisseurs ; si c'était le cas, le fournisseur choisi afficherait
« Désactivé — Voir beacon-host sur le PC ». Un firmware antérieur affiche
l'état générique « Quotas indisponibles ».

Comme tout message `quota`, il remplace l'instantané du fournisseur : les
anciennes valeurs ne reviennent pas. Le prochain `quota` sans `status`
réaffiche les quotas. Un `status` qui n'est pas une chaîne compte comme
« autre valeur » (signalé : `quota.status inconnu`).

Une erreur passagère (réseau, serveur, limite de requêtes) n'est **pas** un
`status` : l'hôte continue d'envoyer la dernière mesure avec son âge
(`age_s`), et le Beacon la grise quand elle vieillit (voir [hote.md](hote.md),
« Ce qui est émis »).

### Copilot : `month`

Copilot n'a qu'une fenêtre : les **crédits premium du mois** (requêtes
premium de GitHub Copilot). En plus de la part utilisée, elle porte le compte
des crédits :

```json
{"quota":{"provider":"copilot","test":false,"age_s":0,"next_in_s":120,
  "month":{"used":0.3952,"reset_in_s":2073600,"count":2371,"limit":6000}}}
```

L'écran montre « 40 % » sur un seul anneau, et « 2 371 / 6 000 » dessous.
`used` peut dépasser `1.0` (dépassement autorisé par l'organisation) :
`count` dépasse alors `limit`. Les mêmes seuils que Claude s'appliquent
(jaune à 80 %, rouge à 95 %).

### Battement

Tout objet JSON valide, même vide, prouve que la liaison est vivante. L'hôte
envoie un message au moins toutes les **10 secondes** par fournisseur ; un
battement suffit quand il n'a pas encore de mesure. Le Beacon tolère ainsi
deux battements manqués avant de se déclarer déconnecté (30 s).

Le battement nomme son fournisseur (`provider` à la racine ; absent : Claude,
comme `{}`) et, si l'hôte n'a **encore aucune mesure** mais en a prévu une
(premier lancement, requêtes limitées), il l'annonce :

```json
{"provider":"copilot","next_in_s":840}
```

`next_in_s` à la racine a le même sens et les mêmes limites que dans `quota`
(secondes avant la mesure, `0` : en cours, invalide → ignoré et signalé). Tant
qu'aucun `quota` de ce fournisseur n'est reçu, son écran affiche « En attente
de données — Mesure dans 14 min ». Chaque battement remplace le précédent du
même fournisseur : `{"provider":"copilot"}` efface l'échéance de Copilot, `{}`
celle de Claude. Dans un message qui contient `quota`, il est ignoré (le
`quota` porte le sien). Un `provider` inconnu à la racine : le battement garde
la liaison, le reste est ignoré et signalé (`provider inconnu`).

### Agents en cours : `agents`

Toute ligne d'un fournisseur (`quota` ou battement) peut porter à la racine
le nombre d'**agents en cours** sur le PC pour l'outil de ce fournisseur :
sessions Claude Code qui travaillent pour Claude, sessions OpenCode actives
sur un modèle GitHub Copilot pour Copilot (comptées par l'hôte, voir [hote.md](hote.md#agents-en-cours)).

```json
{"quota":{"provider":"claude","test":false,"age_s":12,"five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}},"agents":2}
{"provider":"copilot","next_in_s":300,"agents":1}
```

Le fournisseur est celui du `quota`, sinon celui du battement (Claude si
absent). L'écran du fournisseur montre le nombre dans une pastille à côté de
son nom, sur tous ses écrans sauf « Déconnecté » et le message de l'hôte ;
rien à `0`. Chaque ligne remplace le compte précédent du fournisseur : une
ligne sans `agents` le rend inconnu (pas de pastille). Entier de 0 à 999 ;
autre valeur : inconnu, signalé (`agents invalide`). Oublié à la perte de
liaison, comme les quotas.

Protocole **inchangé (v5)** : un firmware plus ancien ignore la clé.

### Notifications : `notif`, `notif_clear`

Les **notifications d'agents** (une session qui attend l'utilisateur ou qui
vient de finir son tour, relevée par l'hôte, voir
[hote.md](hote.md#notifications)) sont des **événements** : l'hôte pousse
chacun **une seule fois**, sur la prochaine ligne de son fournisseur, et
c'est le Beacon qui tient la file.

```json
{"quota":{"provider":"claude","test":false,"age_s":12,"five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}},"agents":1,"notif":[{"kind":"permission","project":"agent_beacon","session":"agent-beacon-97","since_s":185,"seq":1791464230}]}
{"provider":"copilot","notif":[{"kind":"question","project":"site-vitrine","session":"Refonte de la page d'accueil","since_s":0,"seq":1791464231}],"notif_clear":[1791464100]}
```

`notif` : notifications **apparues** depuis la ligne précédente du
fournisseur, 4 au plus par ligne.

| Champ | Valeur |
|---|---|
| `kind` | `permission` (autorisation demandée), `question` (question posée), `failed` (tour en échec), `done` (tour terminé) ; dans cet ordre de priorité |
| `project` | facultatif : dossier de la session, nom seul ; au plus 40 octets UTF-8 |
| `session` | facultatif : nom (Claude Code) ou titre (OpenCode) de la session ; au plus 60 octets UTF-8 |
| `since_s` | secondes depuis le début de l'attente (`permission`, `question`) ou la fin du tour (`failed`, `done`), calculées à l'envoi ; 32 jours au plus. Absent ou invalide : `0` |
| `seq` | entier de 1 à 4 294 967 295, **propre** à la notification. L'hôte numérote chaque nouvelle notification par un nombre plus grand que les précédents, même après un redémarrage (heure Unix au départ) : une nouvelle attente de la même session a un autre numéro |

`notif_clear` : `seq` des notifications **levées** depuis la ligne
précédente (autorisation accordée, question répondue, session repartie ou
fermée, fin oubliée après 12 h), 16 au plus par ligne. Une attente
remplacée par une autre dans la même session donne une levée et une
apparition sur la même ligne.

Côté hôte :

- Le fournisseur est déterminé comme pour `agents`. Une ligne sans ces clés
  ne change rien à la file.
- Un événement n'est **jamais renvoyé** : perdu en route (ligne ignorée,
  carte débranchée ou redémarrée), il est perdu. Une notification apparue
  puis levée avant de partir ne part pas du tout.
- Au-delà des limites par ligne, la suite part sur les lignes suivantes,
  envoyées aussitôt.
- `project` et `session` ne contiennent que de l'ASCII et du Latin-1 (l'hôte
  remplace le reste par `?`). Une ligne qui dépasserait 1 535 octets perd les
  textes des dernières notifications (la session, puis le projet).

Côté Beacon :

- Il ajoute chaque notification apparue à sa file, 16 au plus. Un `seq` déjà
  en file n'est pas ajouté deux fois ; file pleine : la dernière à s'afficher
  est oubliée. Il retire de la file chaque `seq` levé.
- Il coupe `project` et `session` trop longs sans couper un caractère.
- Tant que la file n'est pas vide, il affiche la plus prioritaire, tous
  fournisseurs confondus (sorte, puis la plus ancienne), **à la place des
  quotas**, avec le logo et le nom de son fournisseur ; « +N » dit combien
  d'autres suivent.
- Un appui retire de la file la notification affichée : la suivante
  s'affiche aussitôt, et ainsi de suite jusqu'aux quotas. Un glissement
  sur une notification ne fait rien.
- La file est vidée à la perte de liaison : l'hôte ne renvoie rien.

| Erreur | Traitement | Log |
|---|---|---|
| `notif` ou `notif_clear` n'est pas un tableau | clé ignorée | `notif n'est pas un tableau`, `notif_clear n'est pas un tableau` |
| élément invalide (pas un objet, `kind` inconnu, `seq` hors bornes) | cet élément ignoré, les autres gardés | `notif : element qui n'est pas un objet`, `notif.kind inconnu`, `notif.seq invalide`, `notif_clear : numero invalide` |
| plus de 4 apparues ou de 16 levées | les suivantes ignorées | `notif : trop de notifications, suivantes ignorees`, `notif_clear : trop de numeros, suivants ignores` |

Protocole **inchangé (v5)** : un firmware plus ancien ignore les clés ; une
ligne de plus de 511 octets (limite avant les notifications) y est ignorée
en entier.

### Fournisseur affiché : `show`

L'hôte peut **imposer le fournisseur affiché**, comme un glissement qui le
choisirait (démonstration, scénario sur la carte où `@touch` et `@swipe`
sont ignorés) :

```json
{"show":"copilot"}
```

`claude` ou `copilot` ; le choix reste jusqu'au prochain glissement ou au
prochain `show`, même après une perte de liaison. Une notification affichée reste
devant : `show` change l'écran d'en dessous. Valeur inconnue : ignorée et
signalée (`show inconnu`).

Seule sur sa ligne (ni `quota` ni `provider`, éventuellement avec `message`),
elle ne vaut battement d'aucun fournisseur : la liaison est vivante, mais
agents, mesure prévue et notifications de Claude ne changent pas
(contrairement à `{}`). Ajoutée à une ligne de quota ou de battement, elle ne
change rien au reste de la ligne. `beacon-host` ne l'envoie pas : elle sert
aux scénarios (`scenarios/demo.txt`).

Protocole **inchangé (v5)** : un firmware plus ancien ignore la clé.

### Message plein écran : `message`

L'hôte peut afficher un **message plein écran**, devant tout le reste
(notifications comprises) : écran de titre et de fin d'un scénario,
démonstration.

```json
{"message":{"title":"Agent Beacon","text":"Démonstration : quotas Claude et Copilot"}}
{"message":null}
```

| Champ | Sens |
|---|---|
| `title` | titre, 40 octets au plus (coupé au-delà, sans couper un caractère) |
| `text` | texte, 160 octets au plus ; passe à la ligne |

L'un des deux au moins ; sinon, ou si `message` n'est ni un objet ni `null` :
ignoré et signalé (`message sans titre ni texte`, `message n'est pas un
objet`). Un nouveau `message` remplace le précédent ; `null` le retire, comme
un appui sur l'écran (un appui le retire avant toute notification). Oublié à
la perte de liaison. Les polices couvrent l'ASCII et le Latin-1 : pas d'emoji,
ni de `œ`, `—` ou `’`.

Comme `show`, seul sur sa ligne il ne vaut battement d'aucun fournisseur.
`beacon-host` ne l'envoie pas : il sert aux scénarios (`scenarios/*.txt`).

Protocole **inchangé (v5)** : un firmware plus ancien ignore la clé.

## Beacon → hôte

Le Beacon n'envoie que des logs : des lignes qui commencent par `#`, que
l'hôte peut afficher pour la mise au point mais ne doit pas interpréter
(sauf `# pret`, qui déclenche l'émission).

| Log | Cause |
|---|---|
| `# pret (protocole 5, firmware 46783bf4)` | démarrage terminé ; l'empreinte identifie le firmware flashé (`./dev.sh version`). Le simulateur annonce `# pret (protocole 5)` |
| `# ok` | message compris entièrement |
| `# partiellement ignore : …` | message valide dont une partie a été ignorée (le détail suit, avertissements séparés par `; `) |
| `# ligne ignoree : …` | JSON illisible ou qui n'est pas un objet |
| `# ligne trop longue, ignoree` | plus de 1 535 octets |
| `# liaison perdue : quotas effaces` | aucun message valide depuis 30 s |

## Liaison

```mermaid
stateDiagram-v2
    direction LR
    Deconnecte: Déconnecté
    Attente: En attente de données
    Actif: Quotas reçus
    [*] --> Deconnecte: démarrage
    Deconnecte --> Attente: première ligne valide
    Attente --> Actif: premier quota du fournisseur affiché
    Attente --> Deconnecte: 30 s sans ligne valide
    Actif --> Deconnecte: 30 s sans ligne valide, tout est oublié
```

« Ligne valide » : tout objet JSON, même si une partie en est ignorée. Le
schéma vaut pour le fournisseur affiché : Claude peut avoir ses quotas
pendant que Copilot attend encore les siens.

Le Beacon affiche un fournisseur à la fois ; un glissement sur l'écran passe
à l'autre (un fournisseur `disabled` est sauté). Hors « Déconnecté » et
message de l'hôte, l'écran décrit le
fournisseur affiché, ou celui de la notification. Par ordre de priorité :

| Écran | Condition | Ce qui s'affiche |
|---|---|---|
| Déconnecté | rien reçu depuis le démarrage, ou depuis **30 s** | « Déconnecté — Aucune information reçue » |
| Message | un `message` reçu, ni retiré ni touché | le message, devant les notifications (voir `message`) |
| Notification | la file des notifications poussées (`notif`) n'est pas vide | la plus prioritaire, à la place des quotas (voir `notif`) |
| En attente de données | aucun `quota` du fournisseur affiché depuis la (re)connexion | « En attente de données » — « Mesure dans … » si son dernier battement annonce `next_in_s`, sinon « Liaison USB active » |
| Quotas illisibles | dernier `quota` du fournisseur affiché reçu avec un `status` (sauf `disabled` : jamais affiché, le suivant actif l'est) | état dédié (voir `status`) |
| Quotas | au moins un `quota` du fournisseur affiché depuis la (re)connexion | quotas |

À la perte de liaison, le Beacon **oublie** les quotas de tous les
fournisseurs, les agents, la file des notifications et le message de l'hôte.
Rien n'est restauré à la reprise : il faut de nouveaux messages `quota`. Seul
le fournisseur choisi est gardé. Le détail de chaque écran est dans
[ecran.md](ecran.md).

## Migration depuis la version 4

Ajout du fournisseur `copilot` et de sa fenêtre `month`, des champs `count`
et `limit` dans une fenêtre, et de `provider` à la racine d'un battement.
`reset_in_s`, `age_s` et `next_in_s` sont acceptés jusqu'à 32 jours (30
avant). Un hôte v4 reste compris tel quel (ses battements valent pour
Claude). Un firmware v4 ignore les messages Copilot (`quota.provider absent
ou inconnu`) et applique à Claude l'échéance d'un battement Copilot : le
reflasher.

## Migration depuis la version 3

Ajout des champs facultatifs `age_s` et `next_in_s` dans `quota`. L'hôte
n'envoie plus les fenêtres à `null` au bout de 5 min sans mesure : il garde
la dernière valeur avec son âge (24 h au plus), et le Beacon la grise. Un
firmware v3 ignore les deux champs : il affiche la valeur comme actuelle.

## Migration depuis la version 2

Ajout du champ facultatif `status` dans `quota`. Rien d'autre ne change : un
hôte v2 reste compris tel quel. Un firmware v2 ignore `status` : il grise les
fenêtres envoyées à `null` (« donnée absente »), sans rien inventer.

## Migration depuis la version 1

| Version 1 | Version 2 |
|---|---|
| `{"q5h":0.62}` | `{"quota":{"provider":"claude","five_hour":{"used":0.62}}}` |
| `{"qweek":0.35}` | `"seven_day":{"used":0.35}` dans le même `quota` |
| `{"reset":"14:30"}` (heure locale, 5 h seulement) | `"reset_in_s"` dans chaque fenêtre |
| champs appliqués un par un | instantané complet par fournisseur |
| `alert`, `clear`, réponse `{"t":"ack"}` | remplacés par `notif` et `notif_clear` (événements poussés, file tenue par la carte, retirés au tap sans réponse à l'hôte) ; ignorés s'ils sont envoyés |

Le Beacon logue `# partiellement ignore : ancien format q5h/qweek/reset ignore, …`
quand il reçoit les anciennes clés de quotas.

## Essayer

L'hôte de référence est `beacon-host` ([hote.md](hote.md)) :

```bash
./dev.sh host                      # vers la carte ; quotas réels de Claude et de Copilot
./dev.sh host -test-api            # vers la carte ; quotas d'essai par l'API de test (Bruno, curl)
./dev.sh host -test-api -port -    # lignes affichées sur la sortie standard
```

### Sans hôte

Le simulateur accepte exactement ces lignes sur son entrée standard :

```bash
./dev.sh sim
{"quota":{"provider":"claude","test":true,"five_hour":{"used":0.4,"reset_in_s":3600}}}
{"quota":{"provider":"copilot","test":true,"month":{"used":0.4,"reset_in_s":86400,"count":120,"limit":300}}}
```
