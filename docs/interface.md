# L'interface

Deux vues sur le serveur : une **page de suivi** dans le navigateur, qui sait aussi agir (autoriser, refuser, acquitter, pause, hooks), et une **[icône dans la barre des menus](#icône-de-barre-des-menus)**, en lecture seule pour l'instant.

Le serveur sert la **page de suivi** dans le navigateur, sur `http://127.0.0.1:7342/` (port réglable, [`web.port`](configuration.md#web--page-de-suivi)). Elle sert d'abord à **voir l'avancée de la refonte sur le PC**, avant que les écrans ne soient branchés : elle montre tout ce que le cœur sait, en direct, et s'enrichit à chaque étape (règle de la [feuille de route](../ROADMAP.md)).

![La page de suivi pendant la démonstration : file de notifications avec leur bouton Acquitter, pastilles d'agents, une permission avec son champ de message et ses boutons Autoriser une fois et Refuser, bouton Pause, trois sessions](interface/page-actions-demo.jpg)

Depuis S10, elle montre les **textes calculés par le serveur** ([règles d'affichage](serveur.md#règles-daffichage)), les mêmes que sur les écrans : file de notifications triée avec « +N », libellés français, « depuis 3 min », durées, pastilles d'agents ; elle garde quelques valeurs brutes utiles au suivi (identifiants, heures). L'onglet Statut reste brut. Depuis S14, elle **agit** : voir [Actions](#actions) et leur [sécurité](#sécurité) ; l'onglet Afficheurs montre l'instantané du protocole que recevrait chaque écran (S11).

## Ce qu'elle montre

Trois onglets, chacun à son adresse (favori possible), tous en direct :

- **En cours** (`/`, par défaut) : ce que font les agents, demandes en attente et sessions.
- **Statut** (`/statut`) : le serveur et ses sources.
- **Afficheurs** (`/afficheurs`) : l'instantané du [protocole](../protocol/README.md) que recevrait l'écran rond et le CrowPanel s'ils se branchaient maintenant (capacités, nombre d'éléments envoyés et coupés, taille, JSON tel qu'envoyé).

La barre des onglets annonce ce qui attend dans l'autre : à côté de « En cours », le nombre de demandes en attente (orange) ou, sans demande, de sessions suivies ; à côté de « Statut », un point rouge si une source est en erreur ou si un outil requis manque (pas pour une app Desktop absente, facultative). Le bandeau de pause s'affiche sous la barre, sur tous les onglets ; le bouton **Pause** / **Reprendre** est à droite de la barre.

| Onglet | Partie | Contenu |
| --- | --- | --- |
| les deux | En-tête | version du serveur, état de la liaison avec le serveur (« en direct », ou « serveur injoignable » : la page se reconnecte seule) |
| En cours | Notifications | la file montrée aux afficheurs, la plus urgente d'abord : titre (« Autorisation demandée », « Question posée », « Échec », « Terminé »), session, outil, « à l'instant » / « depuis 3 min » / « il y a 5 min », heure, identifiant, bouton **Acquitter** ; « +N » ; les acquittées sur une ligne à part (leur demande reste en attente) ; agents actifs par fournisseur (pastilles du rond) |
| En cours | Demandes en attente | titre et identifiant (`claude-code/r1`, à donner à `./dev.sh decide`), session avec outil et origine, texte exact et description, boutons **Autoriser une fois** et **Refuser** (bien séparés) avec un champ « message joint au refus », ou « montrée seulement » (question, outil qui ne sait pas répondre), décision en cours, « depuis », secondes avant le délai (décomptées dans la page) |
| En cours | Sessions | « projet · titre », « Claude · Desktop » et fournisseur (marque « autonome » pour `claude -p` et le SDK), état en clair (« Travaille », « Attend une réponse », « Au repos », « En échec »), modèle, branche, « 84 846 tokens », durée depuis le début, dernière mise à jour. Titre, modèle, branche, contexte et début viennent du transcript de Claude Code ([docs/sources.md](sources.md#transcript)) |
| Statut | Serveur | heure de démarrage, durée de marche, pid ; fichier de configuration lu (ou valeurs par défaut) et **toutes** les valeurs effectives ; fichier du journal ; outils suivis (Claude Code, opencode et leurs apps Desktop : trouvés, absents, ou absents mais facultatifs en gris, avec le chemin et quoi faire) ; hooks de Claude Code dans `~/.claude/settings.json` (**installés** en vert, **absents** en gris avec la commande pour les poser, **à revoir** en rouge : autre `beacon-hook`, délais anciens, entrées incomplètes ; relu à chaque affichage ; bouton **Installer**, **Réinstaller** ou **Retirer**, ce dernier après confirmation) ; icône de barre des menus au démarrage ; ressources ; pause. Ce que le serveur écrit dans son journal au démarrage, sans ouvrir le journal. Une clé de configuration ajoutée y apparaît seule. |
| Statut | Sources | chaque source : état (`starting`, `ok`, `error`, `stopped`), depuis quand, raison d'une erreur (service opencode arrêté…), si elle sait répondre aux permissions |
| Afficheurs | Écran rond, CrowPanel | capacités de référence (celles des exemples de `hello`), résumé de l'instantané (sessions, demandes, notifications envoyées et coupées, octets sur 16 Kio), et l'instantané en JSON |

**Ressources** (onglet Statut, bloc Serveur) : ce que consomment le serveur et l'icône, une ligne par processus, par exemple « serveur (pid 123) : 0,1 % CPU · 14,2 Mo en moyenne sur 5 min (pic 16,0 Mo, actuel 14,1 Mo) ». Le processeur est le temps CPU consommé divisé par le temps écoulé sur la fenêtre (100 % = un cœur, comme `top`) ; la mémoire est la mémoire résidente (RSS), moyenne et pic des relevés. Relevés toutes les 10 s par `ps`, fenêtre glissante de 5 min : les premières minutes, la ligne dit la durée vraiment couverte (« sur 40 s »). Une icône relancée repart de zéro ; arrêtée ou désactivée, sa ligne dit « ne tourne pas ». Un relevé raté (ps absent) s'affiche en rouge. Rien n'est écrit sur disque. Voir [docs/serveur.md](serveur.md#ressources).

![L'onglet Afficheurs pendant la démonstration : capacités de l'écran rond, résumé et début de l'instantané JSON](interface/page-afficheurs-demo.jpg)

## Démonstration

```bash
./dev.sh run -demo
```

lance le serveur au premier plan avec une **source de démonstration** : elle joue en boucle (un tour par minute environ) un scénario inventé, avec des sessions Claude Code et opencode qui démarrent, attendent, finissent ou échouent, une permission et une question qui apparaissent puis sont répondues « ailleurs ». La démo n'est jamais lancée par le service, et une décision qu'on lui confie n'exécute rien.

Le service installé tient le verrou : pour la démo, l'arrêter d'abord (`./dev.sh uninstall`, puis `./dev.sh install` pour le remettre), sinon `run` refuse de démarrer.

## Fonctionnement

```mermaid
sequenceDiagram
    participant N as Navigateur
    participant P as Page (internal/web)
    participant C as Cœur
    N->>P: GET / (ou /statut, /afficheurs)
    P-->>N: page complète (onglet rendu en HTML, jeton de la page)
    N->>P: GET /events (SSE)
    P-->>N: event: onglets, notifications, demandes, encours, statut, afficheurs
    loop à chaque changement du cœur, et toutes les 15 s
        C-->>P: changement (Subscribe)
        P-->>N: seulement les morceaux qui ont changé
    end
    N->>P: POST /action/decision (bouton, jeton de la page)
    P->>C: Decide
    P-->>N: « Demande refusée. » (zone de retour)
    C-->>P: changement
    P-->>N: event: demandes (la demande a disparu)
```

- Le serveur rend le HTML avec `html/template` ; la page le reçoit par **htmx** et son **extension SSE** (`hx-ext="sse"` et `sse-connect="/events"` sur la page, `sse-swap` sur chaque zone : barre, notifications, demandes, sessions, statut, afficheurs), qui remplacent chaque zone et se reconnectent seuls. Un morceau identique au dernier envoyé sur le flux n'est **pas renvoyé** : les boutons d'une demande ne sont remplacés que si elle change (un bouton remplacé sous le pointeur perdrait le clic). `page.js` affiche l'état de la liaison, décompte le délai des demandes chaque seconde (heure limite donnée par le serveur, `data-fin`), garde le curseur dans le champ de message pendant un remplacement (le champ lui-même est gardé par `hx-preserve`) et efface les retours d'action réussis après 8 s. Aucune règle d'affichage dans le navigateur.
- La page est rendue à chaque changement du cœur et toutes les 15 s (durées, « depuis 3 min », durée de marche) ; sans rien de neuf, un commentaire garde la liaison. Le flux JSON (`/api/events`) n'envoie que l'état qui a changé.
- Tout est embarqué dans le programme (`go:embed`) : aucun CDN, la page marche hors ligne. htmx **2.0.11** et htmx-ext-sse **2.2.4** sont copiés du registre npm, versions figées, empreintes vérifiées et notées dans [`static/vendor/README.md`](../server/internal/web/static/vendor/README.md) (avec la façon de les mettre à jour) ; un test fige leur SHA-256.

| Route | Réponse |
| --- | --- |
| `GET /` | la page, onglet En cours |
| `GET /statut` | la page, onglet Statut |
| `GET /afficheurs` | la page, onglet Afficheurs |
| `GET /etat` | tous les morceaux à la suite (HTML, pour le débogage) |
| `GET /events` | flux SSE : `onglets` (barre et pause), `notifications`, `demandes`, `encours` (sessions), `statut`, `afficheurs`, chacun seulement s'il a changé ; chaque page ne remplace que les siens (`sse-swap`) |
| `GET /static/…` | feuille de style et script de la page |
| `GET /api/etat` | l'état du cœur en JSON (le `Snapshot` du paquet `core` : pause, sources, sessions, demandes, notifications, au premier niveau) et `resources`, la consommation de chaque processus (`ressources.Stat` : pid, CPU moyen en %, RSS actuel, moyen et pic en octets, durée couverte), pour les clients locaux |
| `GET /api/events` | flux SSE, événement `etat` : le même JSON sur une ligne, à chaque changement (la consommation y est celle du moment de l'envoi, elle ne déclenche pas d'envoi) |
| `GET /api/instantane?modele=round-s3` | l'instantané du protocole que recevrait ce modèle (`round-s3`, `crowpanel-p4` ; 404 sinon), sur une ligne, tel qu'envoyé sur la liaison |
| `POST /hook/claude` | **jeton local** : un événement de hook de Claude Code relayé par `beacon-hook` ; la réponse est ce que le hook recopie (voir [docs/sources.md](sources.md#claude-code)) |
| `POST /api/decision` | **jeton local** : une décision `{"request_id","answer","message","from"}` (`agent-beacon decide`) ; `{"ok":true}`, ou `{"error":"…"}` avec 404 (demande inconnue), 409 (décision en cours, question, pause), 400 (réponse invalide), 502 (l'outil ne l'a pas appliquée) |
| `POST /api/dismiss` | **jeton local** : un acquittement `{"id"}` (`agent-beacon dismiss`) ; `{"ok":true}`, ou 404 (notification inconnue ou déjà levée) |
| `POST /action/decision`, `/action/dismiss`, `/action/pause`, `/action/hooks` | **jeton de la page**, boutons de la page (voir [Actions](#actions)) ; réponse : un morceau HTML pour la zone de retour |

## Actions

Depuis S14, la page agit sur le serveur, comme le feront les afficheurs :

| Bouton | Où | Effet |
| --- | --- | --- |
| **Autoriser une fois** | demande en attente (permission d'un outil qui sait répondre) | décision `allow_once` ; le message éventuel n'est pas transmis |
| **Refuser** | même ligne, bien séparé | décision `deny`, avec le **message** du champ s'il est rempli (1 000 caractères au plus), que l'agent reçoit (Claude Code et opencode le recopient) |
| **Acquitter** | chaque notification | une fin disparaît ; une permission ou une question disparaît des afficheurs **sans être refusée** (la demande reste en attente, décidable) |
| **Pause** / **Reprendre** | barre des onglets | plus aucune décision acceptée (d'où qu'elle vienne), la surveillance continue ; bandeau sur tous les onglets |
| **Installer** / **Réinstaller** / **Retirer** | onglet Statut, ligne des hooks de Claude Code | comme `./dev.sh hooks install` / `uninstall` : `~/.claude/settings.json` modifié, autres hooks intacts, sauvegarde dans le cache ; retirer demande confirmation |

Le résultat s'affiche sous la barre des onglets (« Demande refusée, avec le message. », ou pourquoi pas : « En pause : aucune décision acceptée », « Demande inconnue ou déjà retirée ») ; l'état lui-même arrive par le flux SSE. Une question (`AskUserQuestion`, plan à approuver, formulaire opencode) n'a pas de boutons : on y répond dans l'outil. « Toujours autoriser » n'existe nulle part. Le bouton « libérer le port » d'un afficheur viendra avec la liaison USB (étape 4).

## Sécurité

- Le serveur n'écoute que sur `127.0.0.1` : rien n'est joignable depuis le réseau. Les routes `/api/…` sont soumises aux mêmes règles que la page.
- L'en-tête `Host` doit être `127.0.0.1:<port>` ou `localhost:<port>` ; sinon, réponse 421 et une ligne au journal. Un site tiers qui ferait pointer son nom sur `127.0.0.1` (DNS rebinding) ne peut donc rien lire des sessions.
- Seules `GET` et `HEAD` sont acceptées (405 sinon, `OPTIONS` compris : aucun préflight CORS ne passe), sauf sur les routes à jeton et les actions de la page. Aucun en-tête CORS : un autre site ouvert dans le navigateur ne peut pas lire les réponses.
- **Jeton local** : `POST /hook/claude`, `POST /api/decision` et `POST /api/dismiss` exigent `Authorization: Bearer <jeton>` (comparé en temps constant ; 401 sinon). Le jeton, 32 octets tirés au hasard à chaque démarrage, n'existe que dans la mémoire du serveur et dans `acces.json` (dossier de cache, droits 0600, refusé à la lecture s'il est plus ouvert), écrit seulement une fois le port pris par le serveur (sinon il partirait chez le programme qui tient le port) et retiré à l'arrêt. Ces routes refusent aussi toute requête qui porte un en-tête `Origin` (403) — un navigateur en met un à chaque POST — et tout corps qui n'est pas du JSON (415). Un site tiers ne peut donc ni lire le jeton ni déclencher une action.
- **Actions de la page** (boutons, `POST /action/…`) : chacune exige, et chaque condition seule suffit à refuser (403, rien n'est exécuté, une ligne au journal) :
  - l'en-tête `Origin` de la page elle-même, `http://127.0.0.1:<port>` ou `http://localhost:<port>` exactement : un navigateur le met à toute requête POST et un site ne peut pas le falsifier (absent, `null`, autre site, autre port : refusé) ;
  - `Sec-Fetch-Site: same-origin` quand le navigateur l'envoie (`cross-site`, `same-site` : refusé) ;
  - le **jeton de la page** dans l'en-tête `X-Beacon-Token`, comparé en temps constant : 32 octets tirés au hasard à chaque démarrage, **distinct** du jeton d'`acces.json`, il n'est écrit que dans la page complète (attribut `hx-headers` du `<body>`, que htmx ajoute à chaque action), jamais dans les morceaux poussés, `/api/etat` ni aucun fichier. Un autre site ne peut pas le lire (Host vérifié, aucun CORS, pas de cadre : `frame-ancestors 'none'`) et un formulaire d'un autre site ne peut pas poser d'en-tête ;
  - un corps de formulaire (`application/x-www-form-urlencoded`, 16 Kio au plus ; 415 sinon).

  Un site tiers ouvert dans le navigateur ne peut donc déclencher aucune action ; chaque cas est un test de `internal/web` (autre origine, origine nulle, sans origine, autre port local, `Sec-Fetch-Site` inter-sites, sans jeton, faux jeton, jeton d'`acces.json`, JSON, texte brut, Host d'un autre nom, préflight). Le jeton de la page n'ouvre pas les routes à jeton local, ni l'inverse.
- Politique de contenu stricte (`default-src 'self'`, pas de script en ligne, pas de cadre), que htmx respecte : il est configuré sans `eval` (`allowEval: false`, donc pas de `hx-on` ni d'expressions `js:`), sans balise script dans le HTML reçu, sans style en ligne, et seulement vers le serveur lui-même (`selfRequestsOnly`), `nosniff`, aucun référent, rien en cache.
- Le texte des demandes (une commande peut contenir un secret) n'est affiché que sur cette page locale, échappé, jamais journalisé.

## Icône de barre des menus

Un gyrophare (un dôme sur un socle, trois rayons au-dessus) dans la barre des menus de macOS, teintée par le système en clair comme en sombre. À côté d'elle, le **nombre de demandes en attente** (rien quand il n'y en a pas). Son menu :

| Ligne | Contenu |
| --- | --- |
| Demandes | « Aucune demande en attente », « 2 demandes en attente », ou « Serveur injoignable » quand la liaison est perdue (elle se refait seule) |
| Sessions | nombre de sessions suivies |
| Sources | chaque source et son état (`demo ok`, `claude-code error`…) |
| Pause | « En pause : aucune décision acceptée », seulement en pause |
| Ouvrir la page de suivi | ouvre `http://127.0.0.1:7342/` dans le navigateur par défaut |
| Quitter Agent Beacon | arrête le serveur, donc l'icône ; le service n'est pas relancé avant la prochaine ouverture de session (ou `./dev.sh restart`) |

La pause depuis l'icône et l'alerte de quota arriveront en S17 (la page a déjà son bouton Pause, S14), l'état de l'afficheur avec la liaison afficheurs (S19).

```mermaid
flowchart LR
    L["launchd"] --> S["agent-beacon<br/>Go pur"]
    S -->|lance, relance si plantage,<br/>arrête avec lui| M["beacon-menubar<br/>cgo + AppKit"]
    M -->|GET /api/events| S
    M -->|Quitter : SIGTERM au parent| S
    M -->|open| N["navigateur<br/>page de suivi"]
```

- **Programme à part**, `beacon-menubar` (module Go [`menubar/`](../menubar/), [`fyne.io/systray`](https://github.com/fyne-io/systray), cgo et AppKit), pour que le serveur reste en Go pur, sans dépendance : un plantage d'AppKit n'emporte pas le serveur. Choix tiré de l'[essai](essais/barre-menus.md). `./dev.sh build` compile les deux programmes (l'icône demande les outils en ligne de commande Xcode ; sans eux, le serveur est compilé seul) et `./dev.sh install` les copie côte à côte.
- **Lancement** : le serveur cherche `beacon-menubar` à côté de son propre programme, le lance avec l'adresse de sa page (`-url`) et son pid (`-parent`), recopie sa sortie dans le journal (lignes `icône : …`), le relance après 1 s, 2, 4… jusqu'à 1 min s'il s'arrête sur une erreur, et lui envoie SIGTERM en s'arrêtant (SIGKILL 3 s plus tard s'il ne sort pas). Une icône qui sort avec le code 0 n'est pas relancée. Désactivable par [`menubar.enabled`](configuration.md#menubar--icône-de-barre-des-menus).
- **Lecture** : l'icône suit `GET /api/events` (le même état que la page, en JSON) et se reconnecte seule (1 s, puis jusqu'à 10 s).
- **Quitter** sans action HTTP : l'icône envoie SIGTERM à son parent, seulement s'il est bien le serveur donné par `-parent` ; lancée à la main, elle ne quitte qu'elle-même (« Quitter l'icône »). Une route HTTP d'arrêt sans jeton serait déclenchable par n'importe quel site ouvert dans le navigateur.
- Coût mesuré à l'essai : ~17 Mo de mémoire en plus, 0 % de CPU au repos.
