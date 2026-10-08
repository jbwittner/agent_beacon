# Programme du PC : beacon-host

`beacon-host` est le programme qui tourne sur l'ordinateur et alimente le
Beacon par USB. Il :

- **mesure les quotas réels de Claude**, chez Anthropic, avec le jeton de
  Claude Code ;
- **mesure les crédits premium de GitHub Copilot**, chez GitHub, avec le
  jeton Copilot d'OpenCode ;
- **achemine ces mesures vers le Beacon** sans les altérer : une donnée
  absente reste absente, une mesure ancienne n'est jamais présentée comme
  fraîche, un essai ne passe jamais pour le parcours réel ;
- compte les **agents en cours** sur le PC (sessions Claude Code et OpenCode
  qui travaillent) et pousse leurs **notifications** (autorisation demandée,
  question posée, tour terminé ou en échec), sans requête hors de la machine ;
- lit ses réglages dans un fichier **[`config.json`](#configuration)**
  facultatif ;
- sert un **tableau de bord** local, qui montre dans le navigateur ce que le
  Beacon affiche, la santé de `beacon-host`, sa configuration et ses logs.

Chaque fournisseur a sa source, sa planification et sa ligne : le Beacon les
reçoit tous, et l'utilisateur passe de l'un à l'autre d'un glissement sur
l'écran.
Pour les essais, une **API de test** locale, fermée par défaut, remplace les
quotas réels par des quotas d'essai.

```mermaid
flowchart LR
  anthropic["Anthropic<br/>api/oauth/usage"]
  github["GitHub<br/>copilot_internal/user"]
  essais["Bruno, curl<br/>(-test-api seulement)"]
  sessions["sessions Claude Code<br/>service OpenCode local"]
  beacon["Beacon"]
  navigateur["navigateur"]

  subgraph host["beacon-host"]
    claude["claude.Meter<br/>toutes les 10 min ±10 %"]
    copilot["copilot.Meter<br/>toutes les 2 min ±10 %"]
    poll["poll.Source<br/>une par fournisseur"]
    store["api.Store<br/>127.0.0.1:7341"]
    agents["agents.Counter<br/>relevé toutes les 2 s"]
    feed["feed.Group<br/>un feed.Feed par fournisseur"]
    proto["protocol<br/>une ligne v5 par fournisseur"]
    link["link<br/>toutes les 10 s, ou dès un changement"]
    dash["dashboard<br/>127.0.0.1:7342"]
  end

  claude -->|"GET, jeton Claude Code"| anthropic
  copilot -->|"GET, jeton d'OpenCode"| github
  claude --> poll
  copilot --> poll
  essais -->|"PUT /v1/quota"| store
  sessions --> agents
  poll -->|"instantané, heures absolues"| feed
  store -.->|"à la place des mesures réelles"| feed
  agents -->|"agents, notifications"| feed
  feed --> proto --> link -->|"USB série"| beacon
  feed -->|"feed.Latest"| dash --> navigateur
```

Les mesures tournent chacune dans leur goroutine : une requête lente ne
retarde jamais l'émission USB, qui lit le dernier résultat.

## Lancer

Prérequis : Go 1.27 ou plus (voir le [README](../README.md#prérequis)).

```bash
./dev.sh host                 # quotas réels : Claude toutes les 10 min, Copilot toutes les 2 min
./dev.sh host -test-api       # quotas d'essai par l'API de test sur http://127.0.0.1:7341
```

`./dev.sh host` compile le programme (dans `.pio/host/beacon-host`) puis le
lance au premier plan, jusqu'à **Ctrl-C**. Pour qu'il tourne en permanence,
l'installer comme service (ci-dessous).

Le Beacon peut être branché avant ou après : le programme l'attend, puis
reprend seul après un débranchement.

Sans `-test-api`, `beacon-host` mesure les quotas réels : Claude Code doit
être installé et connecté sur cet ordinateur (voir [Quotas réels](#quotas-réels-de-claude)),
et OpenCode connecté à Copilot pour les crédits Copilot (voir
[Crédits Copilot](#crédits-copilot)). Tant qu'aucune mesure n'a réussi, il
tient la liaison par des battements, et le Beacon affiche « En attente de
données ».

### Vérification au démarrage

Au démarrage, et avec `-check` (donc à `./dev.sh install` et `restart`),
`beacon-host` dit dans ses logs, pour chaque outil dont il a besoin d'après
`config.json`, s'il le trouve :

```
beacon-host 2026/10/08 14:00:00 Claude Code : installé (/Users/moi/.claude), connecté (trousseau macOS (« Claude Code-credentials »))
beacon-host 2026/10/08 14:00:00 OpenCode : installé (/Users/moi/.local/share/opencode), Copilot connecté (fichier /Users/moi/.local/share/opencode/auth.json), service local arrêté : agents OpenCode comptés dès qu'il tourne
```

| Vérifié | Quand | Comment |
| --- | --- | --- |
| Claude Code installé | quotas Claude ou agents Claude Code suivis | dossier `$CLAUDE_CONFIG_DIR`, sinon `~/.claude` (créé au premier lancement) |
| Claude Code connecté | quotas Claude réels | élément « Claude Code-credentials » du trousseau (macOS), sinon `.credentials.json` |
| OpenCode installé | crédits Copilot ou agents OpenCode suivis | dossier `~/.local/share/opencode` (`$XDG_DATA_HOME`) |
| Copilot connecté | crédits Copilot réels | entrée `github-copilot` dans `auth.json` |
| Service OpenCode en marche | agents OpenCode suivis | `service.json` présent, processus vivant |

Un manque dit ce qu'il coûte (« quotas Claude indisponibles », « agents
OpenCode non comptés »…) et quoi faire. Rien n'est bloquant : le programme
démarre quand même et reprend seul dès que l'outil est là (identifiants relus
chaque minute, service OpenCode relu toutes les 2 s). La vérification ne fait
aucune requête réseau et ne lit aucun secret : le trousseau n'est interrogé
que sur l'existence de l'élément (`security` sans `-w`, donc sans demande
d'autorisation), et l'entrée `github-copilot` n'est pas décodée.

### Installer comme service (macOS)

```bash
./dev.sh install              # compile, installe et lance le service
./dev.sh install -interval 2m # options passées à beacon-host (vérifiées avant d'installer)
./dev.sh restart              # relance le service après une modification de config.json (vérifié avant)
./dev.sh status               # état (pid, dernier code de sortie) et dernières lignes de log
./dev.sh logs                 # suit les logs (Ctrl-C quitte la lecture, pas le service)
./dev.sh uninstall            # arrête et retire le service ; les logs et config.json restent
```

**Mettre à jour** : `git pull && ./dev.sh install`. Le programme est recompilé,
remplacé, et le service relancé. Les options de la ligne de commande ne sont
pas gardées d'une installation à l'autre : mettre plutôt les réglages
dans [`config.json`](#configuration), qui reste en place.

| | |
|---|---|
| Service | LaunchAgent `tech.wittner.agent-beacon.host` (`~/Library/LaunchAgents/`), dans la session de l'utilisateur : c'est ce qui donne accès au trousseau, où Claude Code range son jeton |
| Programme | copié dans `~/Library/Application Support/agent-beacon/beacon-host` : `./dev.sh clean` ne le casse pas |
| Démarrage | à l'ouverture de session ; relancé s'il s'arrête sur une erreur (30 s au plus tôt) ; pas relancé après un arrêt normal |
| Logs | `~/Library/Logs/agent-beacon/beacon-host.log` (aussi lisible dans Console.app), datés ; au-delà de 1 Mo, l'ancien devient `.log.1` à la prochaine installation |

**Le port série n'a qu'un utilisateur** : `./dev.sh upload`, `monitor`,
`flash`, `send` et `host` mettent le service en pause le temps de la commande,
puis le relancent (même après Ctrl-C). Un `beacon-host` lancé à la main, lui,
n'est pas mis en pause : l'arrêter (Ctrl-C) avant `upload`, `monitor` ou
`send`.

**Un seul `beacon-host` à la fois** par utilisateur : un verrou
(`~/Library/Caches/agent-beacon/beacon-host.lock`, `~/.cache/…` sous Linux)
fait s'arrêter une seconde instance avec le pid de la première
(« un autre beacon-host tourne déjà (pid …) »). `./dev.sh install` refuse de
s'installer tant qu'un `beacon-host` lancé à la main tourne. Le verrou est
libéré par le système même après un plantage.

Au premier accès au trousseau, macOS peut demander l'autorisation pour
`security` : répondre « Toujours autoriser ». Tant que la demande est
ouverte, aucune mesure de Claude n'est faite (2 min au plus, puis nouvel
essai).

`install`, `restart`, `uninstall`, `status` et `logs` ne fonctionnent que sur macOS pour
l'instant : ailleurs, ils s'arrêtent sur une erreur. Lancer alors
`./dev.sh host` à la main.

### Options

| Option | Défaut | Sens |
|---|---|---|
| `-test-api` | fermée | ouvre l'API de test, **à la place** des quotas réels |
| `-config <chemin>` | voir [Configuration](#configuration) | fichier de configuration ; donné ainsi, il doit exister |
| `-test-api-addr <hôte:port>` | `127.0.0.1:7341` | adresse de l'API ; boucle locale obligatoire |
| `-ui-addr <hôte:port>` | `127.0.0.1:7342` | adresse du [tableau de bord](#tableau-de-bord) ; boucle locale obligatoire ; `-ui-addr ""` le ferme |
| `-interval <durée>` | `10m` | intervalle entre deux requêtes chez Anthropic (±10 %) ; au moins `1m` |
| `-copilot-interval <durée>` | `2m` | intervalle entre deux requêtes chez GitHub (±10 %) ; au moins `1m` |
| `-port <chemin>` | détecté | port série du Beacon ; `-` = sortie standard (voir [plus bas](#sortie-standard)) |
| `-max-age <durée>` | `24h` | au-delà, la mesure n'est plus envoyée (fenêtres absentes) ; en deçà, elle part avec son âge ; doit dépasser `-interval` et `-copilot-interval` |
| `-heartbeat <durée>` | `10s` | intervalle maximal entre deux émissions ; doit rester sous 30 s |
| `-v` | | journalise chaque ligne envoyée et chaque `# ok` reçu |
| `-check` | | vérifie les options et `config.json`, dit si Claude Code et OpenCode sont là ([vérification au démarrage](#vérification-au-démarrage)), puis s'arrête (utilisé par `./dev.sh install`, `restart`, `config`) |

Le port est détecté par son identifiant USB : le premier port Espressif
(VID `303A`, celui de l'USB intégré de l'ESP32-S3). Si plusieurs cartes sont
branchées, la première est prise et les autres sont signalées ; `-port` permet
de choisir.

Sauf `-test-api`, `-config` et `-check`, chaque option a sa clé dans
`config.json` (ci-dessous) ; donnée sur la ligne de commande, l'option prime.

### Configuration

Les réglages durables vont dans un fichier `config.json`, **facultatif**, lu
**au démarrage seulement** :

| Système | Fichier |
|---|---|
| macOS | `~/Library/Application Support/agent-beacon/config.json` (dossier du service) |
| Linux | `~/.config/agent-beacon/config.json` (`$XDG_CONFIG_HOME` s'il est défini) |

```bash
./dev.sh config               # chemin du fichier et vérification de son contenu
./dev.sh restart              # le service relit le fichier (vérifié avant de relancer)
```

Chaque réglage part de sa valeur par défaut, puis du fichier, puis de
l'option de la ligne de commande s'il y en a une. Le fichier peut ne donner
que quelques clés :

```json
{
  "interval": "15m",
  "providers": { "copilot": false },
  "notifications": { "done": false }
}
```

| Clé | Défaut | Sens |
|---|---|---|
| `port`, `ui_addr`, `test_api_addr` | `""`, `127.0.0.1:7342`, `127.0.0.1:7341` | comme les [options](#options) `-port`, `-ui-addr`, `-test-api-addr` |
| `interval`, `copilot_interval`, `max_age`, `heartbeat` | `"10m"`, `"2m"`, `"24h"`, `"10s"` | durées entre guillemets (`"90s"`, `"1h30m"`), comme les options du même nom |
| `verbose` | `false` | comme `-v` |
| `providers.claude`, `providers.copilot` | `true` | `false` : **aucune requête** chez ce fournisseur ; le Beacon le retire de la rotation (statut `disabled`, voir [protocole](protocole.md)), ses notifications restent montrées. Au moins un reste actif |
| `notifications.permission`, `.question`, `.failed`, `.done` | `true` | `false` : cette sorte de notification n'est plus envoyée au Beacon (ni apparition, ni levée, ni son), ni journalisée |
| `agents.claude_code`, `agents.opencode` | `true` | `false` : cet outil n'est plus suivi, ni pour la pastille des agents ni pour les notifications ; le service OpenCode n'est plus interrogé |

L'exemple complet, toutes les clés à leur valeur par défaut, est dans
`host/config.example.json`. Une **clé inconnue** ou une **valeur invalide**
est refusée : `beacon-host` s'arrête en nommant la clé et sa provenance
(« interval (config.json) 30s : au moins 1m0s »). `./dev.sh install` et
`./dev.sh restart` vérifient le fichier avant de toucher au service : un
fichier refusé le ferait redémarrer en boucle. Modifier le fichier pendant que
le service tourne ne change rien avant `./dev.sh restart`.

`./dev.sh uninstall` laisse le fichier en place.

## Quotas réels de Claude

Source retenue : l'endpoint qu'utilise `/usage` dans Claude Code.

```
GET https://api.anthropic.com/api/oauth/usage
Authorization: Bearer <jeton OAuth de Claude Code>
anthropic-beta: oauth-2025-04-20
User-Agent: beacon-host (agent_beacon)
```

Il **n'est pas documenté** par Anthropic : son format peut changer sans
préavis.

### Cadence

L'endpoint renvoie des **429 persistants** quand on l'interroge trop souvent
(problème connu des outils qui le pollent chaque minute, souvent avec
`Retry-After: 0`). D'où une planification prudente, commune à Claude et
Copilot (`poll.Source`) :

| | |
|---|---|
| Intervalle | **10 min** par défaut (`-interval`, 1 min au moins), **±10 %** de jitter pour ne pas tomber toujours à la même seconde |
| Après un 429 | `Retry-After` s'il est non nul (une valeur nulle est ignorée), jamais moins que l'intervalle ; sinon 2 × l'intervalle, doublé à chaque nouveau 429 jusqu'à **30 min** (Claude : 20 min, puis 30 min) ; ±10 % ; retour à l'intervalle dès qu'une réponse n'est plus un 429 |
| Jeton expiré ou introuvable | stockage relu chaque minute, **sans** requête chez le fournisseur : reprise rapide après le renouvellement par Claude Code ; aussi quand un 401 l'a révélé |
| Réseau injoignable | nom introuvable, connexion refusée (réveil de l'ordinateur, Wi-Fi pas encore revenu) : la requête n'a pas quitté le PC, nouvel essai dans **1 min** au lieu de l'intervalle |
| Échéance | en heure murale, vérifiée toutes les 5 s : après une veille, la mesure due part dans les 5 s du réveil, et aucune requête ne part avant l'échéance |
| Redémarrage | une mesure interrompue par l'arrêt ne change rien à l'état ; échéance, backoff et dernière mesure gardés dans `~/Library/Caches/agent-beacon/claude-state.json` (`copilot-state.json` pour Copilot ; `~/.cache/…` sous Linux) : une mise à jour ou un redémarrage ne fait pas de requête en plus, et le Beacon retrouve tout de suite la dernière valeur avec son âge ; une échéance plus lointaine que l'attente actuelle (intervalle raccourci, ancienne version) est ramenée à l'intervalle, ou au backoff en cours |

```mermaid
flowchart TD
  tick["toutes les 5 s, heure murale"] --> due{"échéance atteinte ?"}
  due -->|"non"| tick
  due -->|"oui"| measure["Meter.Measure"]
  measure --> result{"résultat"}
  result -->|"arrêt du programme pendant la mesure"| unchanged["rien ne change"]
  result -->|"429"| backoff["Retry-After, au moins l'intervalle<br/>sinon 2 × l'intervalle, doublé à chaque 429<br/>plafond 30 min, ±10 %"]
  result -->|"jeton expiré ou introuvable"| minute["1 min"]
  result -->|"réseau injoignable"| minute
  result -->|"autre réponse ou erreur<br/>(succès, 5xx, délai, accès refusé)"| interval["intervalle ±10 %<br/>backoff remis à zéro"]
  backoff --> save["échéance, backoff et dernière mesure réussie<br/>écrits dans le fichier d'état"]
  minute --> save
  interval --> save
  save --> tick
```

Une mesure en échec ne remplace pas la dernière mesure réussie et ne la
rajeunit pas.

Le Beacon affiche l'échéance (minuteur en bas d'écran) : un ralentissement
dû aux 429 se voit. L'âge d'une mesure est compté en heure murale, veille
comprise : une mesure d'avant la veille n'est jamais présentée comme récente.

Le fichier d'état ne contient aucun secret (heures et pourcentages) ; une
donnée de test n'y est jamais écrite. Illisible, il est ignoré (mesure
immédiate).

### Ce qui est retenu de la réponse

| Réponse | Instantané | Remarque |
|---|---|---|
| `five_hour.utilization` | `FiveHour.Used` = valeur / 100 | pourcentage : `3.0` → `0.03` |
| `seven_day.utilization` | `SevenDay.Used` = valeur / 100 | |
| `….resets_at` | heure absolue du reset | RFC 3339, fractions de seconde et fuseau acceptés |
| moment de la réponse réussie | `AcquiredAt` | jamais une tentative échouée, jamais un champ de la réponse |
| | `Test` = faux | seule source réelle |

- Fenêtre `null` : absente (grisée). Clé absente de la réponse : absente,
  et signalée dans les logs (le format de l'endpoint a pu changer).
- `utilization` absent, `null`, non numérique ou négatif : fenêtre absente,
  signalée. Un `0` mesuré reste `0`. Au-delà de 100, la valeur est gardée.
- `resets_at` absent ou `null` : reset inconnu ; illisible : reset inconnu,
  signalé. La valeur est gardée dans les deux cas.
- Les autres clés (`seven_day_opus`, `extra_usage`…) sont ignorées : ce ne
  sont pas les quotas globaux affichés par le Beacon, et le corps de la
  réponse ne part jamais vers le Beacon.

### Jeton de Claude Code

Lu directement là où Claude Code le range, **en lecture seule** :

| OS | Stockage |
|---|---|
| macOS | trousseau, élément `Claude Code-credentials`, lu par `/usr/bin/security find-generic-password -s … -w` |
| Linux | `~/.claude/.credentials.json` (ou `$CLAUDE_CONFIG_DIR/.credentials.json`) ; permissions attendues `0600`, signalées sinon |
| Windows | `%USERPROFILE%\.claude\.credentials.json` (protégé par les ACL du profil) |

Champs lus : `claudeAiOauth.accessToken` et `claudeAiOauth.expiresAt` (date
Unix en millisecondes ; en secondes aussi accepté). Le reste, dont le
**refresh token, n'est jamais lu**.

À vérifier sur chaque machine (le schéma n'est pas documenté) : nom de
l'élément du trousseau, chemins et unité de `expiresAt`. Sous macOS, le
premier accès peut ouvrir une demande d'autorisation (« Toujours
autoriser ») ; la mesure attend la réponse jusqu'à 2 min. Avec
`CLAUDE_CONFIG_DIR`, Claude Code range son élément du trousseau sous un autre
nom : non pris en charge.

Cycle de vie, à chaque mesure :

1. Jeton absent de la mémoire, ou expirant dans moins de **60 s** : relire le
   stockage.
2. Jeton relu **expiré** : aucune requête, Beacon « En veille ». Jamais de
   renouvellement par `beacon-host` : Claude Code reste seul à le faire, à sa
   prochaine utilisation.
3. Réponse **401** : relire le stockage, puis **un seul** nouvel essai si le
   jeton relu n'est pas expiré. Second 401 : « Accès Claude refusé ».
4. Le stockage est relu chaque minute tant que le jeton est expiré : dès que
   Claude Code l'a renouvelé, les quotas reviennent seuls (au plus ~1 min),
   sans action sur le Beacon.

### Erreurs

| Cas | Beacon | Ligne envoyée |
|---|---|---|
| jeton expiré | « En veille — Ouvre Claude Code » | `quota` avec `status: token_expired` |
| 401 persistant, 403 | « Accès Claude refusé — Reconnecte Claude Code » | `status: auth_refused` |
| identifiants absents, illisibles, accès refusé | « Claude Code introuvable — Connecte-toi à Claude Code » | `status: no_credentials` |
| réseau, délai (10 s), 5xx, réponse illisible | dernière mesure gardée, grisée avec son âge au-delà de 20 min ; nouvel essai à l'intervalle (1 min si le réseau est injoignable) | dernière mesure avec `age_s` (fenêtres `null` au-delà de `-max-age`, 24 h) |
| 429 | idem ; nouvel essai plus tard (voir [Cadence](#cadence)), visible sur le minuteur | idem |

Les états avec `status` remplacent les quotas tout de suite, même si la
dernière mesure est récente. Voir [protocole.md](protocole.md) (`status`).

### Sécurité

- Le jeton ne vit qu'en mémoire (`claude.Meter`) : jamais copié sur disque,
  jamais journalisé, jamais envoyé au Beacon, jamais rendu par l'API de test.
- Il ne part que dans l'en-tête `Authorization`, vers
  `https://api.anthropic.com` : TLS vérifié (transport par défaut de Go),
  **redirections refusées** (le jeton ne suit pas une redirection).
- Les erreurs ne reprennent ni le jeton, ni les en-têtes, ni le corps des
  réponses, ni la sortie de `security` : seulement un code de sortie ou un
  statut HTTP.
- Aucune écriture dans le stockage de Claude Code.
- Limite : les permissions du compte ne protègent pas contre un programme
  malveillant lancé sous le même compte, un administrateur ou une machine
  compromise. `beacon-host` lit un secret ; il doit être traité comme tel.

### Logs

```
beacon-host 2026/10/08 14:00:00 Claude Code : installé (/Users/moi/.claude), connecté (trousseau macOS (« Claude Code-credentials »))
beacon-host 2026/10/08 14:00:00 OpenCode : installé (/Users/moi/.local/share/opencode), Copilot connecté (fichier /Users/moi/.local/share/opencode/auth.json), service local en marche
beacon-host 2026/10/08 14:00:00 tableau de bord sur http://127.0.0.1:7342
beacon-host 2026/10/08 14:00:00 source : quotas Claude (https://api.anthropic.com/api/oauth/usage, jeton : trousseau macOS (« Claude Code-credentials »)) toutes les 10m0s
beacon-host 2026/10/08 14:00:00 source : crédits Copilot (https://api.github.com/copilot_internal/user, jeton : fichier /Users/moi/.local/share/opencode/auth.json) toutes les 2m0s
beacon-host 2026/10/08 14:00:00 agents en cours : sessions Claude Code (/Users/moi/.claude/sessions), service OpenCode (/Users/moi/.local/state/opencode/service.json)
beacon-host 2026/10/08 14:00:00 mesure périmée après 24h0m0s ; émission toutes les 10s
beacon-host 2026/10/08 14:00:01 Claude : nouvel instantané, mesuré le 2026-10-08 14:00:01, 5 h used=0.03 reset 2026-10-08 16:59, 7 jours used=0.06 reset 2026-10-13 09:00 ; prochaine à 14:10:23
beacon-host 2026/10/08 14:00:01 Claude : mesure à jour, quotas transmis
beacon-host 2026/10/08 14:00:01 Copilot : nouvel instantané, mesuré le 2026-10-08 14:00:01, mois used=0.40005 (2400/6000) reset 2026-11-01 01:00 ; prochaine à 14:02:07
beacon-host 2026/10/08 14:00:01 Copilot : mesure à jour, quotas transmis
beacon-host 2026/10/08 14:02:07 Copilot : mesure inchangée, mesuré le 2026-10-08 14:02:07, mois used=0.40005 (2400/6000) reset 2026-11-01 01:00 ; prochaine à 14:04:02
beacon-host 2026/10/08 18:02:00 Claude : jeton Claude Code expiré : ouvrir Claude Code pour le renouveler
beacon-host 2026/10/08 18:02:00 Claude : quotas illisibles (token_expired), état dédié transmis au Beacon
beacon-host 2026/10/08 18:40:00 Claude : récupération rétablie
```

Chaque mesure réussie a sa ligne : « nouvel instantané » si les valeurs ont
changé, « mesure inchangée » sinon (environ 900 lignes par jour : Copilot
toutes les 2 min, Claude toutes les 10 min), avec l'heure de la suivante.
Chaque erreur, elle, n'est journalisée qu'une fois tant qu'elle se répète.

## Crédits Copilot

Source : l'endpoint qu'interrogent les extensions Copilot pour afficher les
quotas.

```
GET https://api.github.com/copilot_internal/user
Authorization: token <jeton GitHub de Copilot, lu dans OpenCode>
User-Agent: beacon-host (agent_beacon)
```

Il **n'est pas documenté** par GitHub : son format peut changer. GitHub
accepte le User-Agent propre à `beacon-host` : pas besoin de se faire passer
pour une extension Copilot. Même planification que Claude (voir
[Cadence](#cadence)), mais toutes les **2 min** (`-copilot-interval`) : les
crédits bougent à chaque requête premium, et l'endpoint de GitHub supporte ce
rythme. Le backoff part donc de 4 min (4, 8, 16 puis 30 min). GitHub signale
aussi ses limites par un 403 avec `Retry-After` ou `X-RateLimit-Remaining: 0`,
traité comme un 429 ; l'attente vient alors de `Retry-After`, sinon de
`X-RateLimit-Reset`.

### Ce qui est retenu de la réponse de GitHub

Seul `quota_snapshots.premium_interactions` est lu : en offre Business,
complétions et chat sont illimités, seules les requêtes premium sont
comptées. Le reste de la réponse (login, organisations…) n'est jamais lu.

| Réponse | Instantané | Remarque |
|---|---|---|
| `entitlement` | `Month.Count.Limit` | crédits inclus dans le mois |
| `entitlement − quota_remaining + overage_count` | `Month.Count.Used` | crédits consommés, dépassement compris, arrondis vers le bas comme `credits_used` (`quota_remaining` garde les décimales : 3599.7 → 2 400, pas 2 401 ; `remaining` s'il manque) |
| consommés / inclus | `Month.Used` | `2400.3 / 6000` → `0.40005` ; dépasse 1 en dépassement |
| `quota_reset_date_utc` | heure absolue du reset | sinon `quota_reset_date` (jour), à minuit UTC |

- Sans `entitlement`/`remaining` mais avec `percent_remaining` : part
  utilisée = 1 − pourcentage / 100, sans compteur ; signalé.
- `premium_interactions` absent, illimité ou sans valeur : fenêtre absente
  (grisée), signalée. Jamais 0 %.
- Date de reset absente ou illisible : reset inconnu, signalé.

### Jeton Copilot d'OpenCode

Lu dans le fichier d'identifiants d'OpenCode, **en lecture seule** :
`$XDG_DATA_HOME/opencode/auth.json`, sinon `~/.local/share/opencode/auth.json`
(macOS compris) ; permissions attendues `0600`, signalées sinon. Champ lu :
`github-copilot.refresh`, le jeton OAuth GitHub (durable) qu'OpenCode a obtenu
pour Copilot ; `access` (jeton Copilot de courte durée) n'est jamais copié.
Le jeton n'expire pas de lui-même : il est lu une fois, puis relu après un
401 ou un refus, ou tant qu'il est introuvable.

| Cas | Beacon (écran Copilot) | Ligne envoyée |
|---|---|---|
| fichier absent, sans `github-copilot` | « Copilot introuvable — Connecte-toi dans OpenCode » | `status: no_credentials` (fichier relu chaque minute, sans requête) |
| fichier illisible, sans `refresh` | idem | idem |
| 401 | relecture du fichier puis **un seul** nouvel essai ; second 401 : « Accès Copilot refusé — Reconnecte OpenCode » | `status: auth_refused` |
| 403, 404 (compte sans Copilot) | « Accès Copilot refusé — Reconnecte OpenCode » | `status: auth_refused` |
| réseau, 5xx, 429 | dernière mesure gardée, grisée avec son âge (réseau injoignable : nouvel essai dans 1 min) | dernière mesure avec `age_s` |

Après un refus, le fichier est relu à la mesure suivante (à l'intervalle) :
une reconnexion dans OpenCode suffit. Mêmes règles de sécurité que pour
Claude : jeton en mémoire seulement (`copilot.Meter`), envoyé seulement à
`https://api.github.com` (TLS vérifié, redirections refusées), jamais
journalisé ni repris dans une erreur, aucune écriture dans le stockage
d'OpenCode.

## Agents en cours

Toutes les 2 s, `beacon-host` relève les agents qui travaillent, par outil
(`internal/agents`), et ajoute leur nombre à chaque ligne du fournisseur
correspondant (clé `agents`, voir [protocole.md](protocole.md#agents-en-cours--agents)) :

| Outil | Écran | Source | Compté |
|---|---|---|---|
| Claude Code | Claude | `$CLAUDE_CONFIG_DIR/sessions/<pid>.json`, sinon `~/.claude/sessions/` : un fichier par session ouverte, écrit par Claude Code (format **non documenté**) | `status` = `"busy"` et processus `pid` vivant |
| OpenCode 2.x | selon le modèle de la session | service OpenCode local (`opencode serve --service`, auquel se connectent les TUI) : `GET <url>/api/session/active`, puis `GET <url>/api/session/<id>` pour chacune | sessions `"type":"running"`, hors sous-agents (`parentID`), rangées par `model.providerID` : `github-copilot` → Copilot ; autre fournisseur : pas compté |

Un changement part dans la seconde (le Beacon suit un agent qui démarre ou
s'arrête en 2 à 3 s). Les deux sources sont lues dans les deux modes, API
de test comprise : ce ne sont pas des quotas.

- **Claude Code** : les sous-agents ne comptent pas (ils travaillent dans la
  session qui les lance). Un fichier laissé par une session plantée est
  ignoré dès que son processus n'existe plus (hors Unix : pas de
  vérification). Les fichiers `.key` voisins ne sont jamais lus.
- **OpenCode** : adresse et mot de passe du service lus à chaque relevé, en
  lecture seule, dans `$XDG_STATE_HOME/opencode/service.json` (sinon
  `~/.local/state/opencode/service.json`) ; authentification Basic
  `opencode` + mot de passe. Le mot de passe reste en mémoire, ne part que
  vers la boucle locale (adresse refusée sinon, redirections refusées, délai
  500 ms par requête) et n'apparaît dans aucun log. Service arrêté, fichier
  absent ou processus du service disparu : 0 sans erreur. Autre échec (HTTP
  401, réponse illisible) : 0, journalisé une fois (« agents OpenCode : …
  (comptés 0) »), puis « relevé rétabli ». Une TUI lancée avec
  `--standalone` a son propre serveur : ses sessions ne sont pas comptées.
  OpenCode 1.x (sans service) n'est pas pris en charge.
- **Fournisseur du modèle** : une session OpenCode n'est comptée que sur
  l'écran du fournisseur de son modèle (table `openCodeProviders` dans
  `internal/agents`). Une session sur un fournisseur sans écran au Beacon
  (Anthropic, OpenAI…) n'est comptée nulle part, plutôt que sur l'écran d'un
  autre. Ajouter un fournisseur au Beacon : ajouter sa ligne à la table.
  Une session illisible fait échouer le relevé (0, journalisé) plutôt que
  de donner un compte partiel.
- Pourquoi pas un plugin OpenCode : rien à installer côté OpenCode, et l'API
  de plugins 2.x est encore en bêta (les plugins 1.x ne sont plus chargés).
  Les événements de session y existent (`ctx.event.subscribe`, flux
  `GET /api/event` du service), mais le relevé du service suffit (voir
  [Notifications](#notifications)).

## Notifications

Au même relevé (toutes les 2 s), `beacon-host` suit ce que les sessions
attendent de l'utilisateur et **pousse** au Beacon un événement quand une
notification apparaît (`notif`) et quand elle est levée (`notif_clear`), une
seule fois chacun, sur la prochaine ligne du fournisseur (voir
[protocole.md](protocole.md#notifications--notif-notif_clear)) ; la carte tient
la file :

| Notification | Claude Code (fichier de session) | OpenCode 2.x (service local) |
|---|---|---|
| Autorisation demandée | `status: "waiting"`, `waitingFor` = `permission prompt`, `sandbox request` ou `worker request` | demande en attente dans `GET <url>/api/session/<id>/permission` |
| Question posée | `status: "waiting"`, toute autre `waitingFor` (`input needed`, `dialog open`, `goal proposal`, valeur inconnue) | formulaire en attente dans `GET <url>/api/session/<id>/form` |
| Terminé | passage de `busy` à `idle` (ou `shell`) vu par l'hôte | session qui sort de `/api/session/active`, `outcome: "succeeded"` |
| Échec | — (Claude Code ne l'écrit pas) | même chose, `outcome: "failed"` ; `"interrupted"` (Échap) : rien |

Cycle d'une session suivie (une notification au plus par session ; chaque
apparition et chaque levée est un événement) :

```mermaid
stateDiagram-v2
  state "travaille" as working
  state "attend (autorisation ou question)" as waiting
  state "tour fini (terminé ou échec)" as ended
  [*] --> working : vue en cours
  [*] --> waiting : vue en attente, notification apparue
  working --> waiting : attente, notification apparue
  waiting --> working : réponse donnée, levée
  waiting --> waiting : autre attente, levée puis nouvelle
  waiting --> [*] : tour fini ou session fermée, levée sans fin
  working --> ended : fin vue par l'hôte, notification apparue
  working --> [*] : tour interrompu ou session fermée, rien
  ended --> working : la session repart, levée
  ended --> waiting : nouvelle attente, levée puis nouvelle
  ended --> [*] : session fermée ou 12 h passées, levée
```

- **Texte** : projet = nom du dossier (`cwd` pour Claude Code,
  `location.directory` pour OpenCode), session = `name` (Claude Code, souvent
  automatique : « agent-beacon-97 ») ou `title` (OpenCode). Durée depuis
  `statusUpdatedAt` (Claude Code), `time.idle` (fin de tour OpenCode), ou le
  premier relevé qui a vu l'attente (OpenCode ne date pas ses demandes).
  Textes réduits à ce que les polices du Beacon couvrent (ASCII et Latin-1,
  le reste devient « ? »), coupés à 40 octets (projet) et 60 octets
  (session) ; une ligne qui dépasserait 1 535 octets perd des textes,
  jamais des notifications.
- **Fin** : une autorisation ou une question disparaît dès que la session ne
  l'attend plus ; un tour terminé ou en échec, quand la session repart, se
  ferme (fichier supprimé, processus mort, session OpenCode supprimée) ou
  après **12 h** (`noticeRetention` : une session OpenCode n'est jamais
  fermée). Un tour qui finit juste après une attente (refus, Échap) ne donne
  rien : l'utilisateur était là.
- **Au démarrage** : une session déjà au repos ne donne pas de « terminé » ;
  seules les fins vues par l'hôte comptent. Les attentes en cours sont vues
  tout de suite.
- **Claude Code** : seules les sessions interactives (`kind` absent ou
  `"interactive"`) ; `claude -p` et le SDK n'attendent personne.
- **OpenCode** : la demande d'un sous-agent est celle de sa session racine
  (titre et dossier de la racine) ; un sous-agent ne donne jamais de fin.
  Mêmes fournisseurs que le comptage (`openCodeProviders`). Relevé borné à
  1,5 s en tout (3 requêtes par session en cours, une par session finie
  suivie). En erreur, aucun événement OpenCode : le suivi est gardé, les
  notifications restent sur le Beacon ; au retour, ni fausse fin ni nouveau
  numéro.
- **Numéro** (`seq`) : chaque nouvelle notification prend un numéro plus grand
  (heure Unix au départ, puis +1) ; sa levée le reprend.
- **Envoi** : chaque événement part une fois, sur la prochaine ligne écrite
  du fournisseur, et n'est jamais renvoyé : une ligne écrite puis perdue
  (carte qui redémarre, câble arraché pendant l'écriture) le perd. Au plus 4
  apparues et 16 levées par ligne, le reste sur les lignes suivantes,
  envoyées aussitôt. Apparue puis levée avant l'envoi : rien ne part.
- **Port fermé** (Beacon débranché) : rien n'est écrit, les événements
  attendent dans une file par fournisseur (16 apparues et 32 levées au plus,
  les plus anciennes oubliées au-delà) et partent à la reconnexion, après
  `# pret`. Le Beacon, lui, vide sa file à la perte de liaison : une
  notification envoyée avant la coupure n'y revient pas. Ce que le Beacon
  retire au toucher ne regarde que lui.
- **Logs** : une ligne par notification qui apparaît ou disparaît :

```
notification Claude : autorisation demandée, agent_beacon (agent-beacon-97)
notification Claude levée : agent_beacon (agent-beacon-97)
notification Copilot : terminé, site-vitrine (Refonte de la page d'accueil)
```

- Pourquoi un relevé plutôt que le flux d'événements OpenCode
  (`GET /api/event`) : autorisations et questions sont des **états** qu'on
  relit sans risque, qui survivent à un redémarrage de l'hôte ; le flux est
  volatil (événements perdus pendant une déconnexion) et demanderait sa
  propre reconnexion. Une attente de moins de 2 s, c'est que l'utilisateur
  était déjà là. Pas de hook Claude Code non plus : rien à installer, mais
  l'outil en attente (« Bash : git push ») n'est pas connu.

## Tableau de bord

Une page web locale montre ce que le Beacon affiche, sans la carte :

```bash
./dev.sh ui                   # ouvre http://127.0.0.1:7342 dans le navigateur
```

- une carte par fournisseur : anneaux et pourcentages, reset (durée et
  heure), crédits Copilot, pastille des agents en cours, bandeau « données de
  test », heure de la mesure et prochaine mesure ;
- les écrans d'état du Beacon (« En attente de données », « En veille »…),
  avec en plus l'erreur de la dernière mesure (réseau, 429…), que le Beacon ne
  montre pas ;
- l'état de la liaison : Beacon connecté (port, version du firmware) ou non ;
- **Sessions** : chaque session d'agent vue au dernier relevé, la plus
  urgente d'abord (autorisation demandée, question posée, échec, terminé,
  travaille, au repos), avec projet, nom, outil → écran du Beacon et depuis
  quand ; pastille aux couleurs des notifications du Beacon (D55) ;
- **Historique** : courbes des quotas mesurés, Claude sur 7 jours (5 h et
  7 jours), Copilot sur 30 jours, seuils 80 / 95 % en pointillés, valeurs au
  survol (voir [Historique des mesures](#historique-des-mesures)) ;
- **Santé** : version de `beacon-host` (`git describe`, injectée par
  `./dev.sh`) et heure de démarrage, source des quotas, liaison (protocole et
  firmware de la carte comparés à ceux attendus, voir
  [Firmware attendu](#firmware-attendu) ; dernière
  ligne envoyée, accusés « # ok »), dernière mesure réussie et prochaine de
  chaque fournisseur avec la dernière erreur, outils suivis pour les agents
  (erreur du service OpenCode comprise), notifications transmises ou coupées ;
- **Configuration** : le fichier lu et chaque réglage effectif avec sa
  provenance (défaut, `config.json`, option) ; la page ne la modifie pas ;
- **Journal** : les 200 dernières lignes de log, gardées en mémoire (pas lues
  dans le fichier de log du service).

Les notifications y figurent par l'état des sessions ; le tableau de bord ne
les acquitte pas.

Ouverte par défaut, avec ou sans `-test-api`, carte branchée ou non. La page
relit `GET /v1/state` toutes les 2 s et `GET /v1/history` toutes les
minutes ; textes, couleurs et remplissages y sont
déjà calculés par `beacon-host` (`internal/dashboard`, testé), avec les mêmes
règles que l'écran du Beacon : seuils 80 % / 95 % sur le pourcentage arrondi,
mesure de plus de 20 min grisée, fenêtre absente ou reset atteint sans valeur.
Thème clair ou sombre selon le système. Une seule page, les sections les
unes sous les autres.

Si le port est déjà pris, `beacon-host` le journalise et continue sans tableau
de bord : le Beacon reste alimenté.

Sécurité : comme l'API de test, boucle locale uniquement (adresse refusée
sinon) et en-tête `Host` vérifié (403 sinon). Lecture seule : aucune requête
ne change ce qu'envoie `beacon-host`. Aucun secret : seulement les valeurs
envoyées au Beacon, les réglages et les logs, où ni jeton ni mot de passe
n'apparaissent jamais. La page ne
charge rien d'ailleurs (`Content-Security-Policy`) et place les données en
texte, jamais en HTML.

### Historique des mesures

Chaque mesure **réelle** est ajoutée à
`~/Library/Caches/agent-beacon/history.jsonl` (ailleurs : le dossier de cache
de l'utilisateur), une ligne JSON par mesure :

```json
{"at":"2026-10-08T12:00:00Z","provider":"claude","windows":{"five_hour":{"used":0.62,"resets_at":"2026-10-08T15:00:00Z"},"seven_day":{"used":0.35,"resets_at":"2026-10-11T08:00:00Z"}}}
```

- aucune requête de plus : seules les mesures faites pour le Beacon sont
  gardées, jamais celles de l'API de test ;
- une mesure aux mêmes valeurs que la précédente n'est gardée qu'au plus
  toutes les 10 min (Copilot est mesuré toutes les 2 min) ;
- 35 jours gardés ; le fichier est réécrit au plus une fois par jour pour
  oublier le plus ancien ;
- tenu seulement quand le tableau de bord est ouvert (`ui_addr` non vide) ;
- fichier illisible : courbes absentes, le reste tourne ; erreur d'écriture :
  journalisée une fois, les courbes restent en mémoire.

Le supprimer remet les courbes à zéro, rien d'autre. Sur la page, deux
mesures à plus de 45 min l'une de l'autre ne sont pas reliées (PC éteint,
`beacon-host` arrêté), et chaque courbe garde 600 points au plus (la plus
haute valeur de chaque intervalle : un pic ne disparaît jamais). Détails :
D56.

### Firmware attendu

`./dev.sh` (`build_go`) injecte dans `beacon-host` l'empreinte du dernier
firmware compilé, celle que donne `./dev.sh version`. À chaque « # pret »,
`beacon-host` la compare à celle de la carte :

```text
beacon-host 2026/10/08 14:00:02 < # pret (protocole 5, firmware 1a2b3c4d)
beacon-host 2026/10/08 14:00:02 attention : le Beacon tourne le firmware 1a2b3c4d, celui compilé avec ce programme est 9f8e7d6c (./dev.sh upload)
```

La ligne **Beacon** de la section Santé passe alors en jaune
(« attendu 9f8e7d6c : ./dev.sh upload »), ou affiche « (à jour) ». Pour
qu'ils restent d'accord : téléverser le firmware, puis installer l'hôte
(`./dev.sh upload`, puis `./dev.sh install`). Sans firmware compilé, ou avec
le simulateur (pas d'empreinte annoncée) : pas de comparaison. Détails : D54.

## API de test

Ouverte seulement avec `-test-api`. Elle sert à essayer le Beacon et la
liaison avec des quotas choisis. Elle **remplace** les quotas réels : les deux
sources ne sont jamais mélangées.

| Requête | Effet |
|---|---|
| `PUT /v1/quota` | dépose un instantané d'essai d'un fournisseur ; il part vers le Beacon dans la seconde |
| `GET /v1/status` | état de la liaison et de l'instantané courant de chaque fournisseur |

```bash
curl -X PUT http://127.0.0.1:7341/v1/quota \
  --data '{"provider":"claude","five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}}'
```

**Tout ce qui passe par l'API part avec `test: true`** (bandeau « données de
test » sur le Beacon), quoi que dise la requête : un essai ne peut pas passer
pour le parcours réel.

### Sécurité

- **Fermée par défaut** : sans `-test-api`, elle n'écoute pas (seul le
  [tableau de bord](#tableau-de-bord), en lecture seule, est ouvert).
- **Boucle locale uniquement** : `-test-api-addr` refuse toute adresse autre
  que `127.0.0.1`, `::1` ou `localhost` ; seuls les programmes de cet
  ordinateur peuvent l'appeler.
- **En-tête `Host` vérifié** : une requête dont le `Host` n'est pas local est
  refusée (403). Une page web ne peut donc pas viser l'API en faisant pointer
  un nom de domaine vers 127.0.0.1.
- Seul `PUT` dépose : depuis un navigateur, un `PUT` vers une autre origine
  demande une autorisation préalable (CORS) que l'API ne donne jamais.
- Corps limité à 4 Ko.
- Aucune donnée secrète ne transite : seulement des quotas d'essai.

### `PUT /v1/quota`

Le corps est un instantané complet des quotas d'un fournisseur, Claude :

```json
{
  "provider": "claude",
  "acquired_at": "2026-10-08T14:00:00+02:00",
  "five_hour": {"used": 0.62, "resets_at": "2026-10-08T15:30:00+02:00"},
  "seven_day": {"used": 0.35, "reset_in_s": 302400}
}
```

ou Copilot :

```json
{
  "provider": "copilot",
  "month": {"used": 0.3952, "reset_in_s": 2073600, "count": 2371, "limit": 6000}
}
```

| Champ | Type | Obligatoire | Sens |
|---|---|---|---|
| `provider` | chaîne | oui | `"claude"` ou `"copilot"` ; chacun a son instantané |
| `acquired_at` | date RFC 3339 | non (réception) | **moment de la mesure** ; une date ancienne permet d'essayer la péremption |
| `five_hour`, `seven_day` | objet ou `null` | non | fenêtres 5 heures et 7 jours ; absente ou `null` = inconnue |
| `month` | objet ou `null` | non | Copilot : crédits du mois ; absente ou `null` = inconnue |
| `….used` | nombre ≥ 0 | oui dans une fenêtre | part utilisée : `0.62` = 62 %, peut dépasser 1 |
| `….resets_at` | date RFC 3339 | non | heure **absolue** du reset |
| `….reset_in_s` | nombre ≥ 0 | non | ou : secondes entre `acquired_at` et le reset |
| `….count`, `….limit` | entiers | non | crédits consommés et inclus (`limit` > 0), les deux ensemble |
| `test` | | | ignoré : toujours vrai |

Les clés inconnues sont ignorées.

Réponse `200` :

```json
{
  "line": "{\"quota\":{\"provider\":\"claude\",\"test\":true,\"five_hour\":{\"used\":0.62,\"reset_in_s\":5400},\"seven_day\":{\"used\":0.35,\"reset_in_s\":302400}}}",
  "state": "fresh",
  "warnings": []
}
```

- `line` : la ligne qui part vers le Beacon (à cet instant), sans `agents`
  ni notifications, ajoutés à l'émission ;
- `state` : `fresh`, ou `stale` si `acquired_at` est déjà plus vieux que
  `-max-age` ;
- `warnings` : ce qui a été ignoré (voir plus bas).

Chaque `PUT` **remplace** l'instantané précédent du même fournisseur. S'il
en arrive plusieurs dans la même seconde, seul le dernier part : c'est l'état
courant qui compte.

Erreurs : `400` (`{"error": "…"}`) si l'instantané est inutilisable, `413` si
le corps dépasse 4 Ko, `405` pour une autre méthode, `403` si le `Host` n'est
pas local. Une requête refusée ne change rien : l'instantané précédent reste.

### Ce qui est vérifié

| Problème | Effet |
|---|---|
| JSON illisible, `provider` absent ou inconnu, `acquired_at` illisible | `400`, rien n'est déposé |
| fenêtre qui n'est pas un objet, sans `used`, `used` négatif ou non numérique | **cette fenêtre** est envoyée absente (`null`), l'autre est gardée ; avertissement |
| `resets_at` / `reset_in_s` illisible ou négatif | valeur gardée, reset envoyé inconnu ; avertissement |
| `resets_at` et `reset_in_s` tous deux présents | `resets_at` l'emporte ; avertissement |
| `count`/`limit` invalides ou seuls | valeur gardée, compteur ignoré ; avertissement |
| fenêtre d'un autre fournisseur (`month` pour Claude…) | ignorée ; avertissement |
| `test: false` | ignoré ; avertissement |

Rien n'est inventé : une valeur invalide n'est jamais remplacée par 0 ni par
une valeur par défaut. Les avertissements sont rendus dans la réponse et
écrits dans les logs.

### `GET /v1/status`

```json
{
  "link": {
    "connected": true,
    "port": "/dev/cu.usbmodem1101",
    "board": "# pret (protocole 5, firmware 46783bf4)",
    "last_line": "{\"quota\":{…}}",
    "last_sent_at": "2026-10-08T14:00:10+02:00",
    "acks": 12,
    "last_log": "# partiellement ignore : …"
  },
  "quotas": {
    "claude": {
      "state": "fresh",
      "age_s": 10,
      "snapshot": {"provider": "claude", "test": true, "acquired_at": "…", "five_hour": {…}, "seven_day": null},
      "next_line": "{\"quota\":{…}}"
    },
    "copilot": {
      "state": "none",
      "snapshot": null,
      "next_line": "{\"provider\":\"copilot\"}"
    }
  }
}
```

| Champ | Sens |
|---|---|
| `link.connected` | port ouvert |
| `link.board` | dernière annonce `# pret` de la carte (version du firmware) |
| `link.last_line`, `link.last_sent_at` | dernière ligne envoyée |
| `link.acks` | `# ok` reçus depuis l'ouverture du port : la carte a compris les messages |
| `link.last_log` | dernier autre log de la carte |
| `quotas.<fournisseur>.state` | `none` (rien déposé : battements seuls), `fresh`, `stale` |
| `quotas.<fournisseur>.snapshot` | instantané courant, heures absolues |
| `quotas.<fournisseur>.next_line` | ligne qui partirait maintenant (sans `agents` ni notifications) |

### Collection Bruno

`host/bruno/` est une collection [Bruno](https://www.usebruno.com/) : une
requête par cas, avec ses assertions.

| Requête | Montre |
|---|---|
| Statut | `GET /v1/status` |
| Quotas ordinaires | deux fenêtres, valeurs transmises telles quelles |
| Fenêtre 7 jours absente | `null` : grisée « donnée absente » |
| Seuils 80 et 95 % | anneaux jaune et rouge |
| Dépassement | 108 %, non plafonné |
| Mesure périmée | `acquired_at` ancien : fenêtres envoyées absentes |
| Fenêtre invalide | `used` négatif : cette fenêtre seule devient absente |
| Requête refusée | fournisseur inconnu : `400` |
| Copilot | crédits du mois avec leur compte |

- Dans l'application Bruno : ouvrir le dossier `host/bruno`, choisir
  l'environnement `local`, lancer `beacon-host -test-api`, puis envoyer les
  requêtes une à une en regardant l'écran.
- En ligne de commande : `./dev.sh api-test` rejoue toute la collection
  (Bruno CLI récupéré par `npx`, Node.js requis), contre un `beacon-host`
  lancé avec `-test-api`.

## Ce qui est émis

Toutes les lignes suivent le [protocole v5](protocole.md). À chaque émission
part une ligne par fournisseur, Claude puis Copilot ; le tableau montre celles
de Claude (sans `agents` ni notifications, voir plus bas), Copilot suit les
mêmes règles avec sa fenêtre `month`.

| Situation | Ligne envoyée | Écran du Beacon |
|---|---|---|
| aucune mesure, rien de prévu (rien déposé dans l'API de test) | `{"provider":"claude"}` (battement) | « En attente de données » |
| aucune mesure, une prévue (premier lancement, backoff après un 429, dernière mesure perdue) | `{"provider":"claude","next_in_s":840}` (battement avec l'échéance) | « En attente de données — Mesure dans 14 min » |
| mesure plus récente que `-max-age` (24 h) | `{"quota":{…}}` avec les valeurs, `reset_in_s`, `age_s` et `next_in_s` recalculés | quotas et minuteur ; au-delà de 20 min, valeurs grisées avec leur âge |
| mesure plus vieille que `-max-age` | `{"quota":{"provider":"claude","test":…,"five_hour":null,"seven_day":null}}` | deux fenêtres grisées « donnée absente » |
| quotas illisibles (jeton expiré, refusé, identifiants absents) | `{"quota":{"provider":"claude","test":false,"status":"…","five_hour":null,"seven_day":null}}` | état dédié (« En veille »…) |
| `beacon-host` arrêté | rien | « Déconnecté » au bout de 30 s |

Détails :

- **Une émission au moins toutes les 10 s**, toujours recalculée : le
  message `quota` sert aussi de battement. Le Beacon tolère deux émissions
  manquées (perte de liaison à 30 s).
- **Envoi immédiat** (dans la seconde) quand un instantané est déposé ou
  mesuré, quand la mesure devient périmée, quand les quotas deviennent
  illisibles ou lisibles à nouveau, quand la prochaine mesure est
  replanifiée (le minuteur du Beacon suit), quand le nombre d'agents change
  ou qu'une notification apparaît ou est levée, et quand la carte annonce
  son démarrage (`# pret`). Une mesure réelle aux mêmes valeurs part donc
  aussi aussitôt, sa prochaine échéance ayant changé (journalisée « mesure
  inchangée »).
- **Une fenêtre inconnue part à `null`**, jamais omise : un message `quota`
  est un instantané complet, et omettre une fenêtre connue l'effacerait.
- **`reset_in_s`** est arrondi vers le bas (le reset n'est jamais annoncé
  plus tard que prévu) ; un reset passé part à `0` (le Beacon grise la
  fenêtre, « reset atteint ») ; un reset à plus de 32 jours, que le Beacon
  rejetterait, part inconnu.
- **Les valeurs `used` ne sont pas transformées** : `0.62` reçu, `0.62` envoyé.
- **`age_s` et `next_in_s`** sont arrondis vers le bas, jamais négatifs ;
  `next_in_s` vaut `0` quand l'échéance est passée (mesure en cours). L'API
  de test n'envoie pas `next_in_s`.
- **`agents`** part à la racine de chaque ligne, `0` compris : nombre
  d'agents en cours de l'outil du fournisseur (voir
  [Agents en cours](#agents-en-cours)). **`notif`** et **`notif_clear`**
  aussi, seulement quand un événement attend (voir
  [Notifications](#notifications)).
- `beacon-host` n'envoie jamais `show` ni `message` : ces clés servent aux
  scénarios (`beacon-send`).

### Pourquoi une mesure ancienne reste affichée

Avec des requêtes espacées de 10 min, et jusqu'à 30 min après des 429,
retirer une mesure au bout de 5 min viderait l'écran à chaque ralentissement.
Or ces pourcentages bougent lentement : une valeur de 20 min reste utile. La
mesure part donc avec son âge (`age_s`) ; le Beacon la grise au-delà de
20 min et affiche « il y a … », jusqu'au reset de sa fenêtre. Au-delà de
`-max-age` (24 h), elle n'est plus envoyée. Voir [decisions.md](decisions.md)
(D16, D28).

## Liaison avec la carte

```mermaid
sequenceDiagram
  participant H as beacon-host (link)
  participant B as Beacon
  H->>B: ouverture du port, DTR et RTS bas
  Note over B: si elle vient de démarrer (branchée, bouton)
  B-->>H: # pret (protocole 5, firmware …)
  Note over H: 4 s au plus, sinon émission quand même
  H->>B: une ligne par fournisseur
  loop chaque seconde
    Note over H: relecture des sources et des agents
    opt changement, ou 10 s depuis la dernière émission
      H->>B: une ligne par fournisseur
      B-->>H: # ok (message compris)
    end
  end
  alt carte redémarrée (bouton, rebranchement)
    B-->>H: # pret
    H->>B: renvoi immédiat
  else ligne pas écrite en 5 s, ou câble débranché
    Note over H: file de sortie vidée, port fermé (abandon après 5 s)
    Note over H: nouvelle ouverture toutes les 2 s, carte détectée à nouveau
  end
```

1. **Ouverture.** DTR et RTS sont demandés bas (pas de mode téléchargement).
   L'ouverture ne redémarre pas la carte : elle garde son état, et
   beacon-host lui renvoie tout de toute façon. Seul `beacon-send` la
   redémarre exprès (impulsion sur RTS, `serialport.Reset`).
2. **Attente de `# pret`** (4 s au plus) : une carte qui vient de démarrer
   (branchée, bouton) perdrait ce qui arrive avant. Déjà en marche, elle ne
   l'annonce pas : l'émission commence après le délai.
3. **Émission** comme décrit plus haut. Une ligne qui ne part pas en **5 s**
   (carte figée encore branchée, tampon USB plein) arrête la session : la file
   de sortie est vidée (sous macOS, fermer le port attendrait sinon la fin de
   l'écriture, jamais), le port refermé puis rouvert comme après une coupure.
   La ligne coupée par le vidage est ignorée par la carte, les suivantes
   passent. Une fermeture encore bloquée après 5 s est abandonnée : ni la
   liaison ni l'arrêt du programme n'en dépendent.
4. **Coupure** (câble débranché, carte éteinte) : le port est refermé et
   rouvert toutes les 2 s, en détectant à nouveau la carte (son nom peut
   changer). Une même erreur n'est journalisée qu'une fois. Pendant l'attente,
   les sources sont relues chaque seconde comme en liaison : leurs erreurs et
   leurs nouvelles mesures s'affichent dans les logs même sans carte.

Le Beacon n'envoie que des logs (`# …`). `beacon-host` les affiche préfixés
par `<`, sauf `# ok` (affiché avec `-v`, compté dans `link.acks`) ; il ne les
interprète pas, sauf `# pret`, qui déclenche un renvoi, et dont la version de
protocole est vérifiée (avertissement si ce n'est pas `protocole 5`).

Les logs de `beacon-host` vont sur la sortie d'erreur, horodatés ; avec
l'API de test :

```
beacon-host 2026/10/08 14:00:00 Claude Code : installé (/Users/moi/.claude)
beacon-host 2026/10/08 14:00:00 OpenCode : installé (/Users/moi/.local/share/opencode), service local en marche
beacon-host 2026/10/08 14:00:00 tableau de bord sur http://127.0.0.1:7342
beacon-host 2026/10/08 14:00:00 API de test sur http://127.0.0.1:7341
beacon-host 2026/10/08 14:00:00 source : API de test http://127.0.0.1:7341
beacon-host 2026/10/08 14:00:00 agents en cours : sessions Claude Code (/Users/moi/.claude/sessions), service OpenCode (/Users/moi/.local/state/opencode/service.json)
beacon-host 2026/10/08 14:00:00 mesure périmée après 24h0m0s ; émission toutes les 10s
beacon-host 2026/10/08 14:00:00 liaison ouverte : /dev/cu.usbmodem1101
beacon-host 2026/10/08 14:00:01 < # pret (protocole 5, firmware 46783bf4)
beacon-host 2026/10/08 14:00:01 Claude (API de test) : aucune mesure valide, battements seuls (Beacon « En attente de données »)
beacon-host 2026/10/08 14:00:01 Copilot (API de test) : aucune mesure valide, battements seuls (Beacon « En attente de données »)
beacon-host 2026/10/08 14:00:05 Claude (API de test) : nouvel instantané, mesuré le 2026-10-08 14:00:05, données de test, 5 h used=0.62 reset 2026-10-08 15:30, 7 jours used=0.35 reset 2026-10-11 22:00
beacon-host 2026/10/08 14:00:05 Claude (API de test) : mesure à jour, quotas transmis
```

## Essayer sans la carte

### Simulateur derrière un port série virtuel

```bash
./dev.sh sim-port
# → # port du simulateur : /dev/ttys004
./dev.sh host -test-api -port /dev/ttys004    # dans un autre terminal
# puis les requêtes Bruno, ou curl
```

`sim-port` (`host/cmd/sim-port`) ouvre le simulateur en mode passif (il
n'envoie ni quotas ni battement de lui-même) derrière un pseudo-terminal :
`beacon-host` le voit comme une carte, avec le même code série. On voit ainsi
sur l'écran simulé les envois, la péremption, et la perte de liaison quand on
arrête `beacon-host` (30 s). Les lignes tapées dans le terminal de
`sim-port` vont au simulateur (`@shot capture.bmp`, `@quit`).

Le même port sert à `beacon-send` : `./dev.sh send -port /dev/ttys004
scenarios/parcours.txt` rejoue un scénario sur le simulateur comme sur la
carte (`scenarios/demo.txt` fait le tour des fonctions).

### Sortie standard

```bash
./dev.sh host -test-api -port -
```

Les lignes du protocole sont écrites sur la sortie standard (les logs restent
sur la sortie d'erreur) : utile pour lire exactement ce qui part, ou pour
alimenter le simulateur par un pipe (`… -port - | .pio/build/sim/program`).
Pas d'attente de `# pret` dans ce mode, et le programme s'arrête quand le
pipe se ferme.

## Code

```
host/
├── go.mod                      module Go (go.bug.st/serial pour le port série)
├── cmd/beacon-host/main.go     options, choix des sources (Claude et Copilot, ou API de test), choix du port, lancement
├── internal/quota/             instantané (heures absolues, compteurs), lecture et validation du JSON d'essai
├── internal/poll/              planification des mesures réelles : intervalle, jitter, backoff 429, état gardé sur disque
├── internal/claude/            quotas Claude : jeton de Claude Code (lecture seule), requête, réponse → instantané (Meter)
├── internal/copilot/           crédits Copilot : jeton d'OpenCode (lecture seule), requête, réponse → instantané (Meter)
├── internal/agents/            agents en cours (sessions Claude Code, service OpenCode) et suivi des notifications
├── internal/protocol/          instantané → ligne du protocole v5 (péremption, reset_in_s, status, battement, agents, notif)
├── internal/feed/              relie source et protocole par fournisseur ; Group les émet ensemble ; journalise les changements une fois ; Latest pour le tableau de bord
├── internal/link/              liaison : attente de « # pret », émission, reprise, état (Monitor)
├── internal/api/               API de test : un magasin par fournisseur, routes, contrôle du Host
├── internal/dashboard/         tableau de bord : page intégrée, GET /v1/state calculé en Go
├── internal/serialport/        détection (VID 303A) et ouverture du port
├── internal/single/            une seule instance par utilisateur (verrou flock)
├── internal/scenario/          lecture des scénarios (scenarios/*.txt) pour beacon-send
├── internal/simport/           pont port virtuel ↔ simulateur passif
├── cmd/beacon-send/main.go     rejoue un scénario sur la carte (./dev.sh send)
├── cmd/sim-port/main.go        simulateur derrière un port virtuel (./dev.sh sim-port)
└── bruno/                      collection Bruno de l'API de test
```

Règles :

- **Le temps est un paramètre** (`now`) dans `quota`, `protocol`, `feed`,
  `api`, `agents` et `dashboard` : les tests fixent l'heure.
- **`link` ne connaît pas le contenu** des lignes : il les demande à un
  `Feed` (une ligne par fournisseur). Il se teste avec une fausse carte
  (`net.Pipe`).
- **Une donnée absente n'est pas zéro** : pointeur `nil` pour une fenêtre ou
  un compteur inconnus, `ResetsAt` nul pour un reset inconnu.
- **L'API ne touche pas la liaison** : elle dépose dans un `api.Store`, que
  la liaison relit chaque seconde (deux goroutines, un mutex).
- **La mesure réelle ne touche pas la liaison** non plus : `poll.Source.Run`
  mesure dans sa goroutine, la liaison lit le dernier résultat (un mutex).
  `Poll` fait une mesure et rend l'attente suivante : les tests le pilotent
  avec une horloge fixée et un faux `Meter`.
- **Le tableau de bord ne touche pas la liaison** : il lit les derniers
  `feed.Report` publiés dans `feed.Latest` à chaque relecture, et l'état du
  `link.Monitor`.

### Ajouter une source de quotas

`feed.Source` est l'interface d'une source de quotas :

```go
type Source interface {
	Refresh(now time.Time) (changed bool, warnings []string, err error)
	Current() *quota.Snapshot
	NextAt() time.Time
}
```

Deux implémentations : `api.Store` (essais) et `poll.Source` (réel), qui
planifie les mesures d'un `poll.Meter` : `claude.Meter`, `copilot.Meter`. Un
Meter doit dater chaque mesure (`AcquiredAt`) du moment de la récupération
réussie, donner des heures de reset absolues, dire si une requête est partie
chez le fournisseur (`requested`), rendre un `*quota.RateLimitError` sur un
429 et un `*quota.UnavailableError` quand l'utilisateur doit agir (le feed
envoie alors un `status`). Un nouveau fournisseur demande aussi sa valeur dans
`quota.Providers`, ses fenêtres dans `protocol.Message` et côté firmware (voir
[architecture.md](architecture.md#ajouter-un-fournisseur)) ; il se branche
dans `main.go`, sans toucher à `link`. Pour qu'il compte des agents OpenCode,
ajouter sa ligne à `openCodeProviders` (voir [Agents en cours](#agents-en-cours)).

## Tests

```bash
./dev.sh host-test            # go vet + tests de tous les paquets
./dev.sh host-test -race -v   # options passées à go test
./dev.sh api-test             # collection Bruno, contre un beacon-host lancé avec -test-api
```

| Paquet | Vérifie |
|---|---|
| `quota` | lecture du JSON : valeurs intactes, toujours `test`, datation à la réception, fenêtre invalide → absente seule, rendu au format d'entrée |
| `claude` | identifiants : lecture seule, ms ou s, champs absents, JSON corrompu, trousseau absent ou refusé, permissions, aucune erreur ne cite le secret ; requête : URL et en-têtes, 401/403/429/5xx/délai distincts, corps limité, certificat invalide et redirection refusés sans envoi du jeton ; réponse : pourcentages, fractions et fuseaux, zéro mesuré, fenêtre null/absente/invalide, reset invalide, clés en plus ignorées ; cycle du jeton : marge de 60 s (59/60/61 s), jeton relu expiré sans requête (relu chaque minute), 401 puis succès, second 401 sans troisième appel, 403, reprise après renouvellement |
| `copilot` | identifiants d'OpenCode : `github-copilot.refresh` seul, absent / sans jeton / JSON corrompu, permissions, jeton jamais affiché ; requête : en-têtes, 401/403/404/429/403 limité/5xx, redirection refusée ; réponse Business réelle (2 371 / 6 000, reset minuit UTC), dépassement, quota absent / illimité / pourcentage seul, reset illisible ; mesure : jeton lu une fois, absent sans requête, 401 relu une fois puis refusé et relu à la mesure suivante, 403/404 refusés, 5xx passagère |
| `poll` | erreur réseau sans rajeunir la mesure, mêmes valeurs sans émission anticipée, attente après 429, `Refresh` jamais bloqué par une requête, échéance planifiée (intervalle, ±10 %, backoff jusqu'à 30 min, `Retry-After` nul ignoré, identifiants relus chaque minute sans requête, ou après un 401 qui les a perdus ; réseau injoignable réessayé dans la minute), état gardé au redémarrage (mesure interrompue sans effet ; échéance, backoff, dernière mesure avec compteurs ; ancien fichier de Claude relu ; aucune requête avant l'échéance ; fichier illisible ignoré ; jamais de donnée de test) |
| `agents` | comptage : sessions Claude Code `busy` au processus vivant, dossier absent = 0, relevé au plus toutes les 2 s, sessions OpenCode rangées par fournisseur du modèle, service absent sans erreur, réponses invalides, mot de passe jamais dans une erreur ; notifications : autorisation et autres attentes Claude Code, fin de tour, rien pour une session déjà au repos ni après une attente répondue, nouveau `seq` pour une nouvelle attente, sessions non interactives ou mortes ignorées, priorité, logs ; OpenCode : autorisation et formulaire, fins (succès, échec), fin gardée jusqu'à la reprise ou la suppression, oubliée après 12 h, attente d'un sous-agent sous sa racine, erreur sans événement ; événements envoyés une fois, levée avant l'envoi abandonnée, surplus sur la ligne suivante |
| `protocol` | lignes identiques aux exemples de `protocole.md` (Claude, Copilot), lignes `status`, battement nommant son fournisseur, compteurs, `age_s` et `next_in_s` (arrondis, jamais négatifs, absents sans échéance), `null` pour l'inconnu, `0` mesuré ≠ absent, `reset_in_s` décroissant, péremption, reset passé/lointain, taille ≤ 1 535 octets avec 4 notifications apparues et 16 levées au pire, textes retirés d'une ligne trop longue |
| `feed` | une ligne par fournisseur (Group), logs préfixés du fournisseur, chaque mesure journalisée, envoi immédiat d'un nouvel instantané, du passage à « périmé », d'un blocage, de son changement de motif et de la reprise, d'une nouvelle échéance (sans log) ; erreur passagère sans blocage ; erreurs journalisées une fois ; agents par fournisseur, événements de notification envoyés une fois, état publié pour le tableau de bord |
| `link` | attente de `# pret`, émission sans `# pret` après délai, battement, renvoi au redémarrage de la carte, reprise après débranchement, carte figée rouverte (file vidée avant fermeture), arrêt pendant une écriture bloquée, fermeture bloquée abandonnée, sortie standard, état exposé, source relue sans carte branchée |
| `api` | dépôt en donnée de test dans le magasin du fournisseur, ligne rendue, avertissements, refus (400, 405, 404, 413), état, refus d'un `Host` non local |
| `dashboard` | page servie avec sa `Content-Security-Policy`, `Host` non local refusé, état avant la première relecture ; fenêtres Claude, mois Copilot avec son compte, mesure ancienne grisée, mesure périmée sans valeur, reset passé, `status` à la place des quotas, attente de la première mesure, liaison, durées et milliers |
| `single` | seconde instance refusée avec le pid de la première, verrou repris après libération |
| `scenario` | lecture d'un scénario : messages, commentaires, `@wait`, `@shot`, `@touch`, `@swipe`, `@quit`, arrêt sur Ctrl-C |
| `simport` | pont : hôte → simulateur, logs `#` seuls vers l'hôte, commandes de la console, fin du simulateur |

Parcours manuel de bout en bout : `./dev.sh sim-port`, puis `./dev.sh host
-port …` (quotas réels) ou `./dev.sh host -test-api -port …` et la collection
Bruno (voir plus haut), ou la vraie carte.

## Vérifications

Ce que le programme du PC garantit, et comment le vérifier.

### Acheminement des quotas

| Vérification | Comment |
|---|---|
| Une entrée identifiée côté PC est reçue par le Beacon sans altération de valeur, de sens ou de fenêtre | `used` transmis tel quel, chaque fenêtre sous sa clé (tests `protocol`, requêtes Bruno) ; la réponse du `PUT` montre la ligne envoyée ; `link.acks` compte les `# ok` du Beacon |
| Les informations manquantes restent distinctes des valeurs mesurées | fenêtre inconnue ou invalide → `null`, reset inconnu → pas de `reset_in_s` ; un 0 mesuré part comme `0` |
| Une retransmission ne transforme pas une ancienne acquisition en donnée fraîche | heures absolues : `reset_in_s` et `age_s` recalculés à chaque émission ; au-delà de `-max-age`, fenêtres envoyées absentes |
| Les essais sont distingués du parcours réel | tout ce qui passe par l'API de test part avec `test: true` → bandeau « données de test » ; l'API est fermée par défaut |

### Lecture des quotas Claude

| Vérification | Comment |
|---|---|
| Accès et provenance démontrés sur une source réelle, sans secret dans les preuves ni vers le Beacon | sur une machine où Claude Code est connecté (`./dev.sh host`) : log « nouvel instantané » sans bandeau « données de test », valeurs comparées à `/usage` dans Claude Code. Le jeton n'apparaît dans aucun log, aucune erreur, aucune ligne (tests `claude`) |
| Fenêtres, valeur, unités et resets identifiés sans inventer de champ | `five_hour` / `seven_day`, `utilization` en %, `resets_at` RFC 3339 (d'après une réponse réelle) ; clé absente signalée dans les logs |
| Le résultat réel alimente l'émission USB | `claude.Meter` planifié par `poll.Source`, branché sur `feed` / `link`, `Test` faux |
| Intervalle configurable, sans déclencher de 429 | `-interval` ; un essai par minute déclenche des 429 persistants (problème connu de l'endpoint) : **10 min** par défaut, avec jitter et backoff jusqu'à 30 min |
| Parcours réel Claude → PC → USB → Beacon | sur la carte : `./dev.sh host` (ou le service), quotas affichés sans bandeau « données de test », identiques à `/usage` |
