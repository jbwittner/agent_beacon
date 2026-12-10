# Décisions

Les choix qui tiennent Agent Beacon : la règle, la raison, et où elle vit. Une décision isolée doit pouvoir changer sans effet de bord ; avant d'en changer une, lire sa raison.

Numérotation : les décisions reprises de l'ancien système (beacon-host et le firmware Arduino du rond, tag `v1.4.0`) **gardent leur numéro** D1 à D56, cité ailleurs ; celles de la refonte partent de **D57**. Un numéro n'est jamais réutilisé : une décision abandonnée garde le sien, dans la liste [Abandonnées](#abandonnées). L'archive complète de v1 se lit dans l'historique git (`git show v1.4.0:docs/decisions.md`). La conception d'ensemble est dans [la conception de la refonte](superpowers/specs/2026-12-07-refonte-agent-beacon-design.md), la mise en page des écrans dans [sa conception](superpowers/specs/2026-12-10-crowpanel-mise-en-page-design.md).

```mermaid
flowchart LR
  R["Décisions"]
  R --> P["Principes de la refonte : D57 à D63"]
  R --> S["Sources et agents : D42 D43 D53 D55 D64 D65"]
  R --> Q["Quotas mesurés : D15 D16 D18 D21 D22 D25 D26 D27 D31 D32 D56 D66"]
  R --> L["Liaison et protocole : D2 D7 D17 D19 D54 D67 D68"]
  R --> E["Ce que montrent les écrans : D1 D3 D5 D6 D11 D13 D28 D34 D40 D41 D46 D48 D50 D69 à D72"]
  R --> I["Page, icône, réglages : D63 D73 D74"]
  R -.-> X["Abandonnées"]
```

## Principes de la refonte

| # | Sujet | Choix retenu | Pourquoi | Où |
| --- | --- | --- | --- | --- |
| D57 | Jamais d'autorisation implicite | Une permission n'est accordée que par un geste explicite (page, afficheur qui a reçu cette demande avec cette réponse, `./dev.sh decide`). Délai dépassé (`requests.timeout_s`), liaison perdue, serveur arrêté, source qui redémarre : **aucune décision**, l'outil reprend la main et demande lui-même. Première décision gagnante, pause = toute décision refusée. Testé. | Une commande autorisée par erreur ne se rattrape pas ; une demande laissée à l'outil, si. | `server/internal/core` (cycle des demandes), `internal/link` (`decision` contrôlée sur le dernier instantané), `displays/common/link.*` |
| D58 | Un serveur, des afficheurs qui ne font que de la mise en page | Le serveur `agent-beacon` suit les outils et calcule toutes les **conclusions** (niveaux, textes français, durées, compteurs, ordre de la file) ; un afficheur place ce qu'il reçoit et choisit ses couleurs selon les niveaux, sans aucun seuil ni règle. | Une règle à un seul endroit, testée en tableaux ; un nouvel écran ne recopie rien ; un firmware ne se reflashe pas pour un changement de texte. | `server/internal/display`, `internal/protocol` ; `displays/` |
| D59 | Protocole public des afficheurs | Une ligne JSON par message : `hello` (identifiant, modèle, firmware, rubriques qu'il sait afficher, taille maximale, réponses, sons), `snapshot` complet, `decision`, `dismiss`, `result`, `error`. Rubriques envoyées = cochées dans la fiche ∩ annoncées ; instantané réduit par priorité sans jamais dépasser la taille de l'écran. Lecture tolérante (champ inconnu ignoré). Version du protocole dans le `hello`, écart = `error`. Assez documenté pour écrire un écran sans lire le serveur. | Des afficheurs interchangeables, un écran qui annonce ce qu'il sait faire plutôt qu'un serveur qui connaît chaque modèle. | `protocol/README.md`, `protocol/examples/` (tests des deux côtés) |
| D60 | Fiche par écran | `afficheurs.json` : une fiche par identifiant d'écran (tiré de l'adresse MAC), créée au premier `hello`, nom et rubriques réglés depuis la page, éditable à la main (édition valide adoptée, invalide = plus rien d'écrit ni d'ouvert) ; ports jamais ouverts, VID:PID en plus. | Plusieurs écrans à la fois, chacun avec ses rubriques (un écran visible par d'autres sans les détails de session). | `server/internal/displays`, onglet Afficheurs |
| D61 | Hook `command` de Claude Code | Claude Code est suivi par un binaire `beacon-hook` (hook `command`) qui transmet chaque événement au serveur et tient la `PermissionRequest` ouverte jusqu'à la décision ; silencieux et sans effet si le serveur ne répond pas. Les hooks HTTP sont écartés. Pose dans `~/.claude/settings.json` sans toucher aux autres hooks, avec sauvegarde. | Essai du 8 décembre ([hooks](essais/hooks-claude.md)) : le hook `command` est le seul qui permet de répondre de façon fiable ; un serveur arrêté ne doit rien casser dans Claude. | `server/cmd/beacon-hook`, `internal/sources/claude` |
| D62 | Icône de barre des menus à part | `beacon-menubar`, binaire Go à part (cgo, AppKit), lancé et relancé par le serveur ; il ne fait qu'afficher ce que donne `/api/events` et appeler la pause. | Le serveur reste sans cgo et sans dépendance, utilisable sans icône ([essai](essais/barre-menus.md)). | `menubar/`, `server/internal/menubar` |
| D63 | Page de suivi qui agit | Page servie sur `127.0.0.1:7342` qui **décide**, acquitte, met en pause, pose les hooks et modifie la configuration (remplace la page en lecture seule de v1, D37). Sécurité : `Host` vérifié, jeton de page aléatoire à chaque démarrage écrit dans la page seulement, `Origin` exact, `Sec-Fetch-Site`, corps de formulaire borné ; routes à jeton (`acces.json`, 0600) pour les commandes, toute requête avec `Origin` refusée ; CSP stricte, rien vers un CDN. | Répondre aux permissions depuis le PC est la raison de la refonte ; une page qui écrit doit résister aux requêtes forgées par un site visité (un test par façon d'essayer). | `server/internal/web`, `internal/access` ; [interface](interface.md#sécurité) |

## Sources et agents

| # | Sujet | Choix retenu | Pourquoi | Où |
| --- | --- | --- | --- | --- |
| D42 | Notifications de Claude Code (reprise, adaptée) | « Terminé » ou « Échec » quand un tour qui travaillait finit, vu par le serveur ; rien au premier coup d'œil sur une session déjà au repos, rien après une attente, rien pour un tour interrompu ; **aucune pour une session autonome** (`claude -p`, SDK). Les événements viennent des hooks (D61) et du transcript, plus des fichiers de session. | Seule la transition dit qu'un tour vient de finir ; personne n'attend un `claude -p`. | `server/internal/sources/claude`, `internal/core` (file) |
| D43 | opencode (reprise, adaptée) | Service local partagé par la TUI et Desktop : flux SSE `/api/event` (repli sans filtre), rechargement complet à chaque connexion, mot de passe de `service.json` en mémoire seulement, boucle locale ; réponses `once` ou `reject`, jamais `always`. Sous-agents jamais montrés, leurs demandes vont à la session racine ; tour interrompu : pas de notification. | v1 relisait toutes les 2 s sans pouvoir répondre ; le flux donne les demandes à temps pour y répondre, et le rechargement à la reconnexion évite toute logique de rattrapage. | `server/internal/sources/opencode` ; [sources](sources.md#opencode) |
| D53 | Vérification des outils au démarrage (reprise) | Au démarrage et avec `check` : une ligne par outil suivi (installé, connecté, service en marche), ce qu'un manque coûte et quoi faire. Jamais bloquant, sans réseau ni lecture de secret. | Un poste sans l'un des outils ne doit pas faire redémarrer le service en boucle. | `server/internal/presence` |
| D55 | Sessions sur la page (reprise, adaptée) | Toutes les sessions suivies, « en cours » (attend, travaille) puis « au repos », avec outil, origine, fournisseur, contexte, durée et dernière activité ; tri et filtre dans la page. | Un écran ne montre qu'un résumé ; la page dit qui attend quoi. | `server/internal/web` (onglet En cours) |
| D64 | Fournisseur d'une session | Le fournisseur vient du modèle utilisé (`github-copilot` → Copilot, `anthropic` → Claude, autre gardé tel quel) ; « via Copilot » quand il diffère de celui que l'outil évoque. Le compteur d'agents d'un fournisseur compte ses sessions qui travaillent ou attendent. | Une session opencode peut passer par Claude ou Copilot : ses quotas sont ceux du fournisseur, pas de l'outil. | `internal/sources/opencode`, `internal/display` (`ProviderCounts`, `Via`) |
| D65 | Acquitter n'est pas refuser | Acquitter une notification la cache sur tous les écrans ; une permission acquittée **reste en attente** dans l'outil. Les notifications sont tenues par le cœur du serveur (pas par chaque écran) ; un écran envoie `dismiss` pour celle qu'il montre. | Un appui pour faire place nette ne doit jamais refuser une commande ; une file unique garde les écrans d'accord. | `internal/core` (file), `displays/round-s3/ui/notice_view.*` |

## Quotas mesurés

| # | Sujet | Choix retenu | Pourquoi | Où |
| --- | --- | --- | --- | --- |
| D15 | Datation des mesures (reprise) | Heures absolues (mesure, reset, prochaine mesure) dans l'état et l'historique ; les secondes relatives des instantanés sont recalculées à chaque envoi. | Sans date de mesure, impossible de savoir si une valeur est ancienne. | `server/internal/quotas` |
| D16 | Mesure gardée trop vieille (reprise) | Au redémarrage, une mesure gardée de plus de **24 h** n'est pas reprise. | Ne pas afficher une valeur de plusieurs jours comme dernière mesure. | `internal/quotas` `MaxStateAge` |
| D18 | Données de test distinguées (reprise) | Les quotas de la démonstration (`-demo`) portent `test` : bandeau « données de test » partout. | Un essai ne doit jamais passer pour une mesure réelle. | `internal/quotas` `Demo`, `internal/sources/demo` |
| D21 | Une source à la fois (reprise, adaptée) | `-demo` remplace les mesures réelles par des quotas de test (pas de requête chez Anthropic ni GitHub, pas de reprise de beacon-host) ; jamais dans le service. | Un essai et une mesure réelle ne se mélangent jamais. | `server/cmd/agent-beacon` |
| D22 | Mesure identique (reprise, adaptée) | Dans l'historique, une mesure aux mêmes valeurs que la précédente n'est gardée qu'au plus toutes les 10 min. | Copilot est mesuré chaque minute ou deux : sans cela, l'historique gonfle sans rien dire de plus. | `internal/quotas` `HistoryMinGap` |
| D25 | Unité d'`expiresAt` (reprise) | Millisecondes ; une valeur sous 10¹² est lue en secondes ; absente ou illisible : le jeton est essayé, un 401 le fait relire. | Format de Claude Code non documenté. | `internal/quotas/claude.go` |
| D26 | Veille de l'ordinateur (reprise) | Âges et échéances en heure murale, planificateur qui vérifie souvent : après une veille, une mesure due part vite, jamais avant son échéance. | Les minuteurs s'arrêtent pendant la veille. | `internal/quotas` (planificateur) |
| D27 | Une seule instance (reprise) | Verrou `flock` dans le cache ; une seconde instance s'arrête. | Deux serveurs se disputeraient les ports et doubleraient les requêtes. | `server/internal/single` |
| D31 | Source des crédits Copilot (reprise) | `GET https://api.github.com/copilot_internal/user`, jeton `github-copilot` lu en lecture seule dans `auth.json` d'opencode, User-Agent propre ; Claude : `GET …/api/oauth/usage` avec le jeton de Claude Code lu en lecture seule (trousseau macOS, `.credentials.json` ailleurs), jamais de refresh ni d'écriture, pas d'imitation de Claude Code. Cadence : Claude 10 min par défaut (5 à 15), Copilot 2 min (1 à 15), ±10 %, `Retry-After` respecté, sinon attente doublée jusqu'à 30 min ; échéance et attente gardées sur disque. | Endpoints non documentés : être un client discret et honnête ; un redémarrage ne fait pas de requête avant l'échéance. | `internal/quotas` ; [sources](sources.md#quotas-claude-et-copilot) |
| D32 | Valeur Copilot (reprise) | `premium_interactions` seul ; consommés = droits − restant + dépassement ; part = consommés / droits ; reset du mois à minuit UTC ; illimité ou absent : fenêtre absente. | Le calcul tient aussi en dépassement. | `internal/quotas/copilot.go` |
| D56 | Historique (reprise, adaptée) | Chaque mesure réelle dans `historique.jsonl` (cache), 35 jours ; graphes SVG générés en Go dans l'onglet Quotas (période au choix), sans JavaScript. | Voir quand on atteint ses limites sans requête de plus. | `internal/quotas/history.go`, `internal/charts` |
| D66 | Reprise de beacon-host | Une seule fois au démarrage : historique, prochaine mesure et attente après 429 laissés par beacon-host repris sans jamais toucher ses fichiers ; témoin `reprise-beacon-host.json`. | Pas de requête en trop ni de 429 au premier démarrage du nouveau serveur. | `internal/quotas` `ReprendreBeaconHost` |
| D75 | Jeton de Claude expiré : dernière mesure gardée | Statut `token_expired` avec une mesure : valeurs gardées (niveaux, « périmé », alerte comme d'habitude), `detail` seul « Jeton expiré · lance claude », `refresh` = âge de la mesure ; sans mesure, « Jeton expiré / Lance claude dans un terminal ». Jamais « En veille ». agent-beacon ne renouvelle pas le jeton. | Seul le `claude` en ligne de commande renouvelle le jeton du trousseau (~8 h) ; Claude Desktop ne le touche pas, il expire donc chaque jour sans panne ni rien d'illisible. Le renouveler soi-même demanderait de lire le refresh token et de réécrire le trousseau, au risque d'invalider la connexion du CLI. | `display.KeepsValues`, `display.Quota`, `QuotaLines`, `QuotaAlert` ; afficheurs : `page_quota.cpp` (rond), `page_all.cpp`, `page_tool.cpp` (CrowPanel) |

## Liaison et protocole

| # | Sujet | Choix retenu | Pourquoi | Où |
| --- | --- | --- | --- | --- |
| D2 | Instantané complet (reprise) | Chaque `snapshot` remplace tout le précédent ; ce qui n'y est plus a disparu. | Garder une ancienne valeur la ferait passer pour actuelle. | `displays/common/link.*` |
| D7 | Perte de liaison (reprise) | 30 s sans message valide : « Déconnecté », tout est oublié ; le serveur envoie au moins toutes les 10 s, l'écran un `ping` toutes les 10 s. | 60 s était trop long à constater. | `displays/common/link.h`, `internal/link` |
| D17 | Cadence d'envoi (reprise, adaptée) | Instantané à chaque changement du cœur et toutes les 10 s ; un `hello` relance aussitôt la liaison. | Les textes qui vieillissent (« depuis 3 min ») se mettent à jour, une ligne perdue est rattrapée. | `server/internal/link` |
| D19 | Le PC pousse (reprise) | La carte ne va rien chercher : ni Wi-Fi, ni jeton sur la carte ; tout passe par le serveur. | Les secrets restent sur le PC. | `protocol/README.md` |
| D54 | Firmware attendu (reprise, adaptée) | `./dev.sh firmware` note la version compilée par modèle dans le cache ; un écran qui en annonce une autre est signalé (journal, carte de l'écran en orange), jamais bloqué ; pas pour un simulateur. Version = `git describe` (v1 : empreinte de l'ELF, que les simulateurs n'ont pas). | Une carte restée sur un ancien firmware fait chercher longtemps un bug qui n'existe pas. | `internal/displays/firmware.go`, `internal/link` ; [serveur](serveur.md#firmware-attendu) |
| D67 | Port série prudent | Rien n'est écrit avant un `hello` valide ; DTR et RTS baissés dès l'ouverture (l'ouvrir ne redémarre pas la carte), ouverture exclusive, écriture et fermeture bornées ; **jamais de fermeture avec des octets en attente** (le pilote du CH340K du CrowPanel se coince jusqu'au rebranchement) ; un port se libère pour flasher et se reprend. | Une carte ne doit jamais être redémarrée, figée ou corrompue par le serveur ; deux programmes ne doivent jamais écrire sur le même port. | `server/internal/serial`, `internal/link` |
| D68 | Code commun des écrans | Protocole, liaison, pages, bips et mascottes en C++17 sans dépendance dans `displays/common/`, testé sur le Mac sans matériel ; un firmware n'ajoute que ses pilotes, une mise en page que LVGL ; même code dans le simulateur et sur la carte. | Ce qui se teste sur le Mac ne casse pas sur la carte ; les captures de la doc sont ce que montre la carte. | `displays/common/`, `displays/common/host/lvgl_sim.*` |

## Ce que montrent les écrans

| # | Sujet | Choix retenu | Pourquoi | Où |
| --- | --- | --- | --- | --- |
| D1 | Gris par fenêtre (reprise) | Chaque fenêtre a son niveau ; une fenêtre absente ou périmée est grise, l'autre reste affichée. | Le plus d'information utile sans jamais montrer une valeur absente. | `internal/display` |
| D3 | Part utilisée (reprise) | Pourcentage **utilisé**, sans plafond (108 % possible, anneau plein). | Sens explicite. | `internal/display`, légendes « … · utilisé » du rond |
| D5 | Reset passé (reprise) | Niveau `expired`, valeur retirée. | Elle décrit une période terminée. | `internal/display` |
| D6 | Données de test (reprise) | Champ `test`, bandeau « données de test ». | Jamais passer pour du réel. | protocole, écrans |
| D11 | Seuils sur la valeur affichée (reprise) | `warning` à partir de 80 %, `critical` à partir de 95 %, sur le pourcentage **arrondi** affiché. | Le chiffre lu et la couleur ne se contredisent jamais. | `internal/display` |
| D13 | Bandeau de test neutre (reprise) | Gris clair. | Ne pas ressembler à un niveau. | écrans |
| D28 | Mesure ancienne (reprise) | Au-delà de 20 min (`quotas.stale_min`) : niveau `stale`, valeurs gardées en gris, âge affiché. | Une valeur de 20 min reste utile ; sa couleur de seuil pourrait alarmer à tort. | `internal/display`, `internal/quotas` |
| D34 | Fournisseur sans données (reprise) | « En attente de données » et les états illisibles (« Claude Code introuvable », « Désactivé »…) gardent la mascotte et le nom du fournisseur ; les quotas d'un fournisseur ne sont jamais montrés sur la page de l'autre. | Avec deux fournisseurs, un état sans nom serait ambigu. | `internal/display` `StatusTexts`, `displays/round-s3/ui/page_quota.*` |
| D40 | Couleurs et ordre des notifications (reprise, adaptée) | Permission orange, question bleue, échec rouge, terminé vert ; tout le plein écran du rond dans cette couleur, textes en encre sombre ; la plus urgente d'abord (permission > question > échec > terminé, puis la plus ancienne), « +N ». Affichée directement, sans clignoter (essayé sur la carte, moins lisible). | L'urgence se lit de loin. | `internal/core` (ordre), `displays/round-s3/ui/notice_view.*`, `displays/common/ui/palette.h` |
| D41 | Temps d'une notification (reprise) | « depuis 3 min » pour une attente, « il y a 5 min » pour une fin, « à l'instant » sous une minute ; calculé par le serveur. | Une attente dure, une fin date. | `internal/display` |
| D46 | Sons (reprise, étendue) | Un son à l'arrivée de la notification la plus urgente (`sound` de l'instantané, jamais au premier), rien pour un acquittement. Rond : bips du buzzer de v1 (permission 2 × 80 ms, question 80, échec 400, fin 40) ; CrowPanel : carillons de 1 à 3 notes. | Reconnaître la sorte sans regarder. | `displays/common/beeps.*`, `chime.*` |
| D48 | Message du serveur (reprise, adaptée) | `message` de l'instantané : plein écran devant tout sur le rond (les deux mascottes), bandeau sur le CrowPanel ; un appui le masque sur le rond jusqu'à ce qu'il change. | Prévenir (firmware trop ancien…) sans dépendre d'une notification. | `displays/round-s3/ui/screen.cpp`, `displays/crowpanel-p4/ui/screen.cpp` |
| D50 | Glissement et appui (reprise) | Un glissement change de page (fournisseurs puis Agents sur le rond, outils sur le CrowPanel) ; sur le rond, un appui ne fait qu'acquitter ce qui est affiché (notification, message) et le glissement n'y fait rien. Points de page sur le rond. | Une notification arrivée juste avant le geste ne doit jamais être retirée sans être lue. | `displays/common/pager.*`, écrans |
| D69 | Couleur des anneaux = niveau | Sur le rond, chaque anneau prend la couleur de son niveau (vert, orange, rouge, gris) ; la légende aussi (remplace D10, D12, D35 : une couleur fixe par fenêtre). | Validé sur maquettes : la couleur dit l'état sans lire le chiffre, et se lit pareil sur les deux écrans. | `displays/round-s3/ui/page_quota.*` |
| D70 | Mascottes qui disent l'activité | Les mascottes de v1 au pixel près, communes aux deux écrans : elles bougent quand un agent de leur fournisseur travaille, « ! » quand l'un attend, Copilot fâché sur un quota critique, grises sur une mesure ancienne ou absente. | Le fournisseur et son activité se voient d'un coup d'œil. | `displays/common/mascot_pose.*`, `ui/mascot.*` |
| D71 | Démarrage jusqu'au premier instantané | Écran de démarrage (version, modèle, identifiant) jusqu'au premier instantané, au lieu de 4 s fixes (D49) ; « Déconnecté » ensuite, avec la mascotte grise du fournisseur choisi. | L'identifiant relie la carte à sa fiche ; un démarrage figé de 4 s retardait l'écran utile. | écrans |
| D72 | Le rond ne répond pas | Le rond voit et acquitte, sans Autoriser / Refuser (`can_reply` faux) ; le CrowPanel répond (boutons à plus de 400 px l'un de l'autre, un geste à la fois jusqu'au `result`). | Un écran de 2,1" sans boutons séparés ferait autoriser par erreur. | `displays/round-s3/ui/hello.h`, `displays/common/detail_state.*` |
| D76 | CrowPanel en style terminal | Police à chasse fixe 14 px (JetBrains Mono), cadres fins arrondis avec leur nom dans la bordure, palette Sobre : texte gris, couleur réservée au fournisseur (Claude `#D85A30`, Copilot `#C875D1`, celles des mascottes et du rond) et à ce qui demande l'attention (ambre, rouge, bleu) ; la structure par onglets de S21 est gardée, seule l'allure change ; « terminé » en gris neutre sur le CrowPanel (le rond garde D40). | L'auteur trouvait l'écran trop gros et préférait l'esthétique de Claude Code dans le terminal (choix sur maquettes) ; ce qui attend se voit par la couleur, pas par la taille. | `displays/crowpanel-p4/ui/tui.*`, `displays/common/tui_text.*`, [conception](superpowers/specs/2026-12-10-crowpanel-tui-design.md) |

## Page, icône, réglages

| # | Sujet | Choix retenu | Pourquoi | Où |
| --- | --- | --- | --- | --- |
| D73 | Configuration modifiable à chaud | `config.json` éditable depuis l'onglet Réglages et appliqué sans redémarrer (sauf `web.port`) ; clé inconnue ou valeur hors bornes refusée ; fichier réécrit d'un coup, version vérifiée (409 si édité à la main entre-temps) ; seules les clés différentes des défauts sont écrites (remplace D51 : lu au démarrage seulement). | Changer un délai ou couper une sorte de notification sans perdre l'état en cours ; une faute de frappe ignorée serait pire qu'un refus. | `server/internal/config`, `cmd/agent-beacon/live.go` ; [configuration](configuration.md) |
| D74 | Alerte de quota dans l'icône | L'icône se colore (orange, rouge) et les lignes de quotas du menu viennent du serveur (`quota_alert`, `quota_lines`), aucun seuil recalculé. | Même règle partout (D58). | `menubar/`, `internal/display` |

## Abandonnées

| # | Décision de v1 | Pourquoi abandonnée |
| --- | --- | --- |
| D4 | Le rond décompte le reset à la minute | Le serveur recalcule les textes à chaque instantané (10 s au plus) : une règle de moins dans les firmwares (D58). |
| D8 | Premier démarrage = « Déconnecté » | Remplacée par D71. |
| D9, D23, D29, D33 | Anciens formats et protocoles v3 à v5 | Protocole v1 de la refonte, tolérant, version dans le `hello` (D59). |
| D10, D12, D35 (couleurs) | Couleur fixe par fenêtre | Remplacées par D69 ; le dessin des mascottes de D35 est gardé (D70). |
| D14, D20 | API de test HTTP et collection Bruno | Remplacées par `-demo`, les scénarios (`./dev.sh scenario`, `displays/scenarios/`) et les simulateurs. |
| D24 | `status` inconnu du firmware | Les textes d'un quota illisible viennent du serveur (`title`, `detail`). |
| D30 | `next_in_s` dans un battement | Le serveur donne lui-même le texte (« En attente de données », minuteur « Maj : … »). |
| D36 | Pastille du nombre d'agents | « ● N en cours » et « 🔔 N attend » sous le nom, plus page Agents. |
| D37 | Page en lecture seule | Remplacée par D63. |
| D38, D39 | Notifications en événements, file tenue par la carte, l'écran ne parle pas au PC | File tenue par le serveur, instantané complet, acquittement envoyé (D65). |
| D44 | Textes ramenés au Latin-1 côté hôte | UTF-8 gardé, longueurs bornées par le serveur, « … » par l'écran ; un emoji sans glyphe s'affiche en carré. |
| D45 | Session au premier plan (déjà retirée en v1) | L'app au premier plan ne dit pas quel onglet est regardé. |
| D47 | Fournisseur imposé (`show`) | Les scénarios remplacent les démonstrations sur la carte. |
| D49 | Démarrage de 4 s | Remplacée par D71. |
| D51 | Configuration lue au démarrage seulement | Remplacée par D73. |
| D52 | Fournisseur désactivé retiré de la rotation du rond | Un fournisseur désactivé (`quotas.<fournisseur>.enabled`) garde sa page avec « Désactivé » : aucune requête, et l'écran dit pourquoi il n'y a pas de valeur. |

## Pas encore traité

- **Cause d'une valeur ancienne sur un écran** : une mesure qui n'a pas pu être rafraîchie (réseau, 5xx, 429) est grisée avec son âge, sans dire pourquoi sur l'écran ; la cause est dans le journal et dans l'onglet Quotas (dernier incident).
- **Service hors macOS** : `./dev.sh install` ne sait faire qu'un LaunchAgent ; ailleurs, le serveur se lance à la main.
- **`CLAUDE_CONFIG_DIR` sous macOS** : Claude Code range alors son jeton sous un autre nom d'élément du trousseau ; seul « Claude Code-credentials » est lu (le chemin du fichier, hors macOS, suit la variable).
