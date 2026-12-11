# Code commun des écrans, simulateur console et scénarios

Ce que les deux écrans (le rond ESP32-S3 et le CrowPanel ESP32-P4) font de la même façon vit dans [`displays/common/`](../../displays/common/), en C++17 sans dépendance, testé sur le Mac : lire le protocole, tenir la liaison, garder le dernier instantané, décompter entre deux instantanés, n'envoyer que des gestes permis. Les firmwares n'y ajoutent que leurs pilotes et leur mise en page. Deux outils de dev s'en servent avant toute carte : le **simulateur console**, que le serveur voit comme un écran branché, et le **rejoueur de scénario**, qui joue le serveur devant un écran.

```mermaid
flowchart LR
    subgraph Poste
        S["agent-beacon<br/>(service ou ./dev.sh run)"]
        D["cache/simulateurs/&lt;id&gt;.pty<br/>chemin du pty, verrouillé"]
        P["pty<br/>/dev/ttysNNN"]
        C["sim-console<br/>(displays/console)"]
        J["agent-beacon scenario<br/>(à la place du serveur)"]
    end
    C -- "déclare et verrouille" --> D
    S -- "relit toutes les 10 s" --> D
    S <-- "côté esclave : hello, instantanés, gestes" --> P
    C <-- "côté maître" --> P
    J -. "ou bien, serveur à l'écart" .-> P
    subgraph Carte
        F["firmware<br/>pilotes + mise en page"] --> L["displays/common<br/>(même code)"]
    end
    S <-- "USB série" --> F
```

## `displays/common/`

| Fichier | Rôle |
| --- | --- |
| `json.h`, `json.cpp` | Lecture JSON stricte en arbre (32 niveaux au plus), échappements `\uXXXX` convertis en UTF-8 (paires de substitution comprises, moitié seule → U+FFFD), écriture des chaînes. ESP-IDF 6.1 n'embarque plus cJSON : ce petit lecteur évite une dépendance, comme le serveur. |
| `protocol.h`, `protocol.cpp` | Messages du [protocole](../../protocol/README.md) côté afficheur : `decode` d'une ligne du serveur (`snapshot`, `result`, `error`) avec la tolérance du protocole — champ inconnu ignoré, type inconnu signalé pour être ignoré sans couper, champ obligatoire absent ou d'un mauvais type = message invalide, champ facultatif absent = défaut (vide, 0, ou -1 pour les secondes inconnues) — et `encode_hello`, `encode_decision`, `encode_dismiss`, `encode_ping`. |
| `link.h`, `link.cpp` | La liaison, sans matériel ni fil d'exécution : le firmware lui donne les octets reçus (`feed`), l'heure (`tick`, au moins toutes les 100 ms) et une fonction d'envoi, et dessine `snapshot()` quand `revision()` change. |
| `pager.*` | Pages d'un écran sans LVGL : onglets du CrowPanel ou points de page du rond, glissement sans boucler, retour à la première page après un temps sans toucher (60 s par défaut ; `Pager::kNever` : jamais, pour le rond qui garde la page choisie) ; la page montrée reste tant que sa clé est dans l'instantané, sinon retour à l'accueil. |
| `mascot_pose.*` | Mascottes sans LVGL : humeur d'un fournisseur (`mood_of` : attend > quota critique > mesure périmée ou absente, grise > travaille > immobile, d'après `agents[].activity` et les niveaux des quotas) et pose de chaque image (marche, clignement, « ! » de Claude ; coup d'œil, clignement, yeux fâchés de Copilot), rythmes de l'ancien rond (150 et 100 ms). |
| `hibou.txt`, `owl_pose.*` | Le hibou, mascotte d'Agent Beacon (D83) : `hibou.txt` est le dessin de référence (grille 13 × 14, couleurs, gris, lignes des yeux fermés et du regard), recopié dans `owl_pose.cpp`, `server/internal/owl` et `menubar/internal/icon`, chaque copie vérifiée par un test. `owl_pose` donne la pose de chaque image (150 ms) selon l'humeur : **veille** (boucle de 40 images : regard à gauche, à droite, clignement en fin de boucle, donc yeux ouverts dès l'apparition), **dort** (yeux fermés, « z » d'une taille de plus toutes les 5 images), **endormi gris** (« Déconnecté » : palette grise, aucune animation, `owl_animated` faux). Ce n'est pas un fournisseur : aucune humeur de quota. |
| `saver.*` | Économiseur sans LVGL : allumé après 5 min sans agent qui travaille ou attend (`any_active`, rubrique `agents`) ni toucher ; un toucher ou un agent actif l'éteint aussitôt et relance le délai. |
| `alert.*` | Alerte visuelle sans LVGL : une demande ou une notification jamais vue sur la liaison (pas au premier instantané) reste « à voir » jusqu'à un toucher (`touch`) ou jusqu'à ce qu'elle quitte l'instantané ; `kind` : la sorte la plus urgente à voir (permission > question > failed > done), vide sinon ; `top` : ce qu'il faut montrer (`AlertItem` : sorte, titre, session, depuis, session et notification à ouvrir, `more` autres à voir), la plus urgente — même rang que `kind` —, à rang égal la première de l'instantané, une notification avant une demande seule ; `lost` oublie tout. Une notification de demande compte une fois avec sa demande (`request_id`). Ne dépend pas du son : c'est ce qui avertit un écran muet (le CrowPanel en fait son bord pulsé et son bandeau « qui est en cause »). |
| `detail_state.*` | Détail d'une session (CrowPanel) sans LVGL : ce qu'il montre dans l'instantané (la session, sa permission sinon sa question, la notification d'où il a été ouvert, retrouvée par `session_id`), fermeture quand ni la session ni la notification n'y sont plus ; gestes Autoriser / Refuser / Acquitter par `Link`, un seul à la fois jusqu'au `result` (ou 10 s) — pendant l'attente un autre geste ne part pas (`NotSent`, « Décision précédente en cours. ») ; `close` ferme la vue sans oublier le geste envoyé (S32 : le CrowPanel ferme le détail dès qu'un geste part), `reset` oublie tout (lien perdu) ; `status` / `tone` : texte de la barre d'état (« envoi… · titre », puis 3 s « ✓ Autorisée · titre », « ✗ Refusée », « ✓ Acquittée », refus du serveur ou « Pas de réponse du serveur » en rouge) ; `feedback` : raison d'un geste qui n'est pas parti, pour le détail ouvert (`gesture_text`) ; rouvrir remet les boutons d'une demande décidée. S36 : `focus_target(snapshot)` = la session dont le détail demande le transcript (ouverte, sans permission ni question montrée ; vide sinon) et `FocusSync::sync(link, cible)`, qui appelle `Link::focus` seulement quand la cible change et réessaie au tour suivant si rien n'est parti. |
| `chime.*` | Carillons des notifications sans matériel : notes de chaque sorte (`chime_notes`) et générateur d'échantillons 16 bits mono par morceaux (`ChimePlayer`), voir [Carillons](#carillons) |
| `beeps.*` | Bips du buzzer du rond sans matériel (il ne fait que marche / arrêt) : motif de chaque sorte repris de l'ancien rond (`beeps_for` : permission 2 × 80 ms, question 80 ms, échec 400 ms, fin 40 ms, 90 ms entre deux bips, sorte inconnue = silence) et `BeepPlayer` qui dit à chaque tour si le buzzer doit être allumé |
| `clock.*` | Heure affichée depuis `clock_s` : `clock_hms` (pages, avec les secondes : on voit si l'écran est figé), `clock_hm` (économiseur) ; vide si l'heure est inconnue |
| `line_out.*` | Lignes de sortie d'un firmware : assemble les morceaux du journal et du protocole et ne rend que des lignes entières (une ligne trop longue est coupée) ; le firmware écrit chaque ligne d'un seul tenant sous un verrou, pour qu'une ligne du protocole ne soit jamais coupée par une ligne du journal ([CrowPanel](crowpanel-p4.md#ce-que-fait-le-firmware)) |
| `tui_text.*` | Textes des pages en style terminal (CrowPanel) sans LVGL : barre en caractères blocs (`text_bar` : 20 cases, la case entamée en huitièmes tronqués, 108 % = pleine), glyphes d'un état de session (`state_glyph` : ● ◆ ○ ✗) et d'une sorte de notification (`notice_glyph` : ◆ ? ✗ ✓), sessions actives (`is_active`), listées (`is_listed` : actives ou `recent`), compteurs de la barre d'état (les sessions récentes, listées, ne comptent pas « au repos ») (`status_counts`, `status_text` : « 3 en cours · 2 attendent · 3+ au repos », « + » quand l'instantané a retiré des sessions). |
| `ui/` | Code LVGL commun aux écrans, compilé par les firmwares et les simulateurs, jamais par les tests C++ : `palette.h` (couleurs des fournisseurs, des niveaux, fonds), `mascot.*` (dessin des mascottes de v1.4.0 au pixel près, une taille de pixel par écran, pastille neutre pour un autre fournisseur ; détruite avec son parent sans laisser de minuteur), `owl.*` (le hibou : une boîte de 16 × 17 pixels du dessin, grille à (0, 3), « z » en haut à droite ; une image ne refait que les lignes des yeux ou le « z » ; pas de minuteur pour l'endormi gris ; détruit avec son parent sans laisser de minuteur), `widgets.*` (conteneurs sans défilement, étiquettes sur une ligne coupées par « … », recherches dans l'instantané : quota, agent, humeur, demande d'une session ; comptes à rebours mis à jour sur place, objets qui ouvrent un détail). |
| `host/pty_port.*` | Port série simulé (pty) pour les simulateurs du Mac et de Linux ; jamais compilé pour une carte. |
| `host/scenario.*` | Lecture d'un scénario (même format et mêmes refus que le joueur du serveur), pour les simulateurs graphiques qui le rejouent eux-mêmes et en font les captures ; jamais compilé pour une carte. |
| `host/lvgl_sim.*` | Le simulateur graphique d'un écran (LVGL + SDL2), commun : fenêtre reliée au serveur par un pty, ou captures sans fenêtre (horloge virtuelle, `@touch` / `@drag` par un doigt virtuel, PNG par `@shot`, coins transparents pour un écran rond) ; chaque `displays/<écran>/sim/main.cpp` ne donne que sa taille, son `hello` et sa mise en page. Jamais compilé pour une carte. |
| `tests/` | Tests (`./dev.sh test`, ou seuls : `./dev.sh test-common`), avec leur petit banc `check.h`. |

### La liaison (`Link`)

```mermaid
stateDiagram-v2
    [*] --> Déconnecté : démarrage (hello aussitôt, puis toutes les 2 s)
    Déconnecté --> Relié : snapshot valide (hello arrêtés, ping toutes les 10 s)
    Relié --> Relié : snapshot, result ; 12 s sans message : hello de nouveau, rien effacé
    Relié --> Déconnecté : 30 s sans message valide, tout oublié
    Déconnecté --> Refusé : error
    Relié --> Refusé : error (tout oublié)
    Refusé --> Relié : snapshot (texte du refus effacé)
```

- `hello` au premier `tick`, puis toutes les **2 s** tant qu'aucun instantané n'est arrivé ; de nouveau dès **12 s** sans message valide du serveur (serveur redémarré, port rouvert après Libérer / Reprendre), sans rien effacer. Un `result` ne suffit pas à les arrêter ; un message d'un type inconnu (serveur plus récent) garde la liaison vivante mais ne les arrête pas non plus.
- `ping` toutes les **10 s** une fois relié, sauf pendant la reprise des `hello`.
- **30 s** sans message valide : `Disconnected`, l'instantané est oublié (sessions, demandes, notifications) ; les `hello` continuent toutes les 2 s.
- `error` : `Refused`, `refusal()` donne le texte à afficher en plein écran ; il reste affiché (pas de « Déconnecté » par-dessus) jusqu'au prochain instantané.
- **Gestes** : `decide(id, réponse)` n'envoie rien hors liaison (`NotLinked`), pour une demande absente du dernier instantané (`Unknown`) ou une réponse qu'elle ne propose pas (`NotOffered` : question, écran sans boutons) ; `dismiss(id)` de même pour une notification. La fonction d'envoi du firmware rend faux si la ligne n'a pas pu partir entière : le geste rend alors `NotSent`, jamais `Sent`. Le serveur contrôle de nouveau (pause, première décision gagne) et répond par `result`, lu une fois par `take_result`. Rien ne vaut jamais autorisation : liaison perdue, `result` absent, serveur arrêté.
- **Détail d'une session** (S35) : `focus(id)` envoie le message `focus` (`NotLinked` hors liaison, `NotSent` si l'écriture échoue) et garde la session ouverte ; `focus("")` la ferme ; hors liaison, rien n'est gardé ; une écriture ratée garde la session que le serveur connaît (la dernière partie). Sur le CrowPanel, la liaison perdue ferme le détail : il n'y a rien à redemander au retour. Le serveur oublie le focus à chaque `hello` : la liaison le renvoie au premier instantané qui suit une reprise des `hello`. Le champ `focus` de l'instantané est lu dans `Snapshot::focus` (`has_focus` : présent) : `available`, `reason`, `mode`, `prompt`, `said`, `actions` (`since_s` à faire avancer avec `count_up`), `tasks`, `agents`, `files`.
- `take_sound()` : la sorte de notification à faire sonner, **une fois**.
- **Comptes à rebours** : `countdown(s, maintenant)` (secondes annoncées moins le temps écoulé depuis la réception, au plus bas 0) pour `remaining_s`, `reset_in_s`, `next_in_s` ; `count_up` pour `since_s`, `duration_s` ; -1 (inconnu) reste -1. Les textes (« depuis 3 min ») sont ceux du serveur, mis à jour par l'instantané suivant (10 s au plus).
- **Lignes** : découpées sur `\n` (un `\r` final retiré) ; une ligne plus longue que la taille maximale annoncée (`max_bytes`, saut de ligne compris) est ignorée en entier, la suivante est lue ; ligne invalide ignorée (`ignored_lines()` les compte).

Heures en millisecondes d'une horloge monotone (`esp_timer` sur la carte, horloge virtuelle dans les tests) : les tests font avancer le temps par pas de 100 ms, comme la boucle d'un firmware.

### Carillons

Le son d'une notification (`sound` de l'instantané, rendu une fois par `Link::take_sound`) est un petit carillon généré dans le code, sans fichier audio. Même ordre d'urgence que les bips du rond `v1.4.0` :

| Sorte | Carillon |
|---|---|
| `permission` | trois notes montantes, 880 → 1175 → 1568 Hz, 90 ms chacune, 40 ms entre |
| `question` | deux notes montantes, 988 → 1319 Hz, 90 ms |
| `failed` | deux notes descendantes, 659 → 440 Hz, 180 ms |
| `done` | une note, 1319 Hz, 60 ms |
| autre | silence |

`ChimePlayer(fréquence d'échantillonnage, amplitude)` rend les échantillons par `fill(out, n)` (0 quand c'est fini) sans allouer : la tâche audio du CrowPanel l'appelle en boucle et écrit en I2S. Chaque note monte et descend en 5 ms (`kChimeRampMs`, rampe linéaire) pour ne pas claquer ; un `start` remplace le carillon en cours. Les notes sont réglées à l'oreille sur la carte ([CrowPanel](crowpanel-p4.md)).

### Tests

Les exemples de [`protocol/examples/`](../../protocol/examples/) sont la spécification : les instantanés construits par le serveur doivent se lire ici champ par champ, et les messages écrits par l'afficheur doivent valoir les exemples (même JSON, ordre des membres indifférent). Un test échoue si un exemple d'instantané porte un champ que `protocol.cpp` ne lit pas : un champ ajouté côté serveur doit l'être aussi ici. Les autres tests couvrent le JSON refusé, la lecture tolérante, les messages invalides, et la liaison sur horloge virtuelle (rythme des `hello` et des `ping`, reprise à 12 s, perte à 30 s, refus, gestes, son, comptes à rebours, découpage des lignes).

Compilation par le compilateur C++ du système (clang des outils en ligne de commande Xcode, g++ sous Linux, `-std=c++17 -Wall -Wextra -Werror`), sans cmake. `displays/compile_flags.txt` règle l'éditeur (clangd). La CI les lance chaque jour sous Linux.

## Simulateur console

[`displays/console/`](../../displays/console/main.cpp) : un écran en mode texte, avec la liaison de `displays/common`, branché sur le serveur par un pty.

```bash
./dev.sh sim
./dev.sh sim -id rond-essai -modele round-s3 -rubriques quotas,agents,notifications -sans-reponse
```

Il crée un pseudo-terminal, en tient le côté maître, et écrit le chemin du côté esclave (`/dev/ttys012`) dans `<cache>/simulateurs/<id>.pty`, fichier qu'il **garde verrouillé** (`flock` exclusif) et retire à l'arrêt. Le serveur relit ce dossier toutes les 10 s avec le relevé USB et ouvre le pty comme le port d'une carte : le simulateur apparaît dans l'onglet Afficheurs (port `pty`, modèle « simulateur »), sa fiche est créée à son premier `hello`. Cela marche avec le **service** comme avec `./dev.sh run` : le simulateur montre alors les vraies sessions du poste. Pour un serveur de test (`AGENT_BEACON_HOME`), lancer le simulateur avec la même variable.

Il résume chaque instantané qui change vraiment (pas ceux où seuls les « depuis » bougent) : quotas, agents, sessions, demandes numérotées, notifications numérotées, pause, message ; puis le son, les résultats, les changements d'état (« == relié », « == Déconnecté », « == refusé : … »). On répond au clavier, une commande par ligne (aussi depuis un tube) :

| Commande | Effet |
| --- | --- |
| `a N` / `r N` | autoriser / refuser la demande N (son numéro, ou son identifiant) |
| `x [N]` | acquitter la notification N (la première par défaut) |
| `f N` / `f` | ouvrir le détail de la session N (message `focus`), ou le fermer ; le résumé gagne une ligne `focus : <session> · <prompt> · <n> actions` |
| `e` | réafficher l'instantané en entier |
| `v` | montrer ou cacher les lignes envoyées au serveur |
| `q` | quitter (Ctrl-C aussi) |

Options : `-id` (défaut `sim-console`, clé de la fiche), `-modele` (`console`), `-max-octets` (16 384), `-rubriques` (toutes : `quotas,quota_history,agents,tools,notifications,requests,sessions`), `-sans-reponse` (`can_reply` faux), `-sans-son`, `-dossier` (dossier des simulateurs, défaut : celui du serveur selon `AGENT_BEACON_HOME`), `-v`. Le firmware annoncé est la version du dépôt.

**Sûreté.** Le serveur n'ouvre que le pty d'un fichier encore verrouillé : un simulateur arrêté sans avoir pu retirer son fichier (plantage) n'est jamais suivi, son numéro de pty a pu passer à un vrai terminal. Le verrou est revérifié une fois le pty ouvert, avant tout réglage (`sims.Alive`, appelé par `serial.OpenPTY`) : un simulateur arrêté entre le relevé et l'ouverture laisse son pty refermé intact. Le serveur ne prend le verrou partagé que quelques microsecondes pour sonder ; un simulateur qui démarre à cet instant réessaie (10 fois, 20 ms) avant de conclure qu'un autre du même nom tourne. Le chemin doit être celui d'un pty (`/dev/ttysNNN` sous macOS, `/dev/pts/N` sous Linux) et un périphérique caractère ; le fichier n'est pas suivi s'il est un lien symbolique. Les règles d'un port USB valent ensuite : rien n'est écrit avant un `hello` valide, `ports_exclus` est respecté (« Ne jamais ouvrir » marche aussi pour un simulateur). Le simulateur garde aussi l'esclave ouvert, en mode brut : sans cela le terminal ferait l'écho de ses propres lignes, et chaque fermeture par le serveur lui renverrait une erreur. Il jette ce que le serveur n'a pas lu avant chaque `hello` (des `hello` ne s'empilent pas tant que personne n'a ouvert le port).

`./dev.sh e2e sim` le vérifie de bout en bout : serveur de test avec la démo (vraies cartes branchées exclues d'avance), simulateur relié en moins de 10 s, instantanés reçus, décision acceptée par le serveur et reçue par la source démo, acquittement accepté. Une quinzaine de secondes, aucun token ; lancé aussi par la CI.

## Scénarios

Un scénario joue le serveur devant un écran (simulateur ou carte), pour voir chaque état sans attendre que de vraies sessions le produisent, et préparer les captures de la doc. Les fichiers sont dans [`displays/scenarios/`](../../displays/scenarios/) : `visite.txt` (tous les états : rien de mesuré, vue du rond, tout, pause, message, son), `refus.txt` (poignée de main refusée), `crowpanel.txt` (onglets et pages du CrowPanel, avec `@touch`), `crowpanel-detail.txt` (détail, gestes, glissement sur un bouton par `@drag`), `crowpanel-alertes.txt` (comptes à rebours, alerte, pause, message, heure), `crowpanel-repos.txt` (courbes, économiseur), `crowpanel-demarrage.txt` (écran de démarrage, puis « Déconnecté » par `@silence`), `rond.txt` (pages du rond par glissement : démarrage, Claude, Copilot, Agents, sans boucle), `rond-etats.txt` (niveaux, Copilot critique, mesure ancienne, quota illisible, rien de mesuré, pause, page Agents vide, sans la rubrique sessions, pleine), `rond-notifications.txt` (notifications en file acquittées par `@touch`, échec, message du serveur, « Déconnecté » par `@silence`, refus : la séquence des captures de l'ancien rond), `rond-repos.txt` (économiseur, réveil au toucher et par une notification).

```bash
./dev.sh sim                                         # dans un terminal
./dev.sh scenario displays/scenarios/visite.txt       # dans un autre : le seul simulateur en marche
./dev.sh scenario -sim rond-essai -pause 5s displays/scenarios/visite.txt
./dev.sh scenario -port /dev/cu.usbmodem1101 displays/scenarios/visite.txt   # une carte
```

Une commande par ligne :

| Ligne | Effet |
| --- | --- |
| `{...}` | message du serveur sur une ligne (`snapshot`, `result`, `error`), envoyé tel quel ; le joueur numérote les instantanés lui-même (`seq` 1, 2, …) |
| `// texte`, ligne vide | ignorée |
| `@wait <ms>` | attente |
| `@shot <nom>` | moment d'une capture ; ici une pause (`-pause`, 3 s par défaut) pour regarder l'écran ; les simulateurs graphiques rejouent eux-mêmes le scénario pour écrire le PNG (`./dev.sh captures crowpanel-p4|round-s3`, [crowpanel-p4.md](crowpanel-p4.md#simulateur), [round-s3.md](round-s3.md#simulateur)) |
| `@touch <x> <y>` | appui bref à cette position (pixels de l'écran) ; ici une pause (`-pause`) : le toucher se fait à la main ; les simulateurs graphiques le rejouent eux-mêmes en mode captures |
| `@drag <x> <y> <x2> <y2>` | glissement du doigt de (x, y) à (x2, y2), en six pas de 100 ms ; ici aussi une pause, le geste se fait à la main ; rejoué par les simulateurs graphiques en mode captures |
| `@silence` | le serveur se tait : ni battement, ni instantané au `hello` suivant, jusqu'au prochain message du scénario ; l'écran se dit « Déconnecté » au bout de 30 s (capture de cet état) |
| `@quit` | fin ; sans lui, le joueur continue le battement jusqu'à Ctrl-C |

Comme le serveur, le joueur n'écrit rien avant un `hello` valide (45 s au plus), renvoie le dernier instantané toutes les 10 s (battement), repart à `seq` 1 si l'écran se présente de nouveau, et se tait après un `error`. Le `sound` d'un instantané ne part qu'au premier envoi : battements et renvois après un `hello` l'ont vide, sinon l'écran sonnerait toutes les 10 s. Il affiche ce que l'écran envoie (décisions, acquittements, journal de démarrage d'une carte) sans rien décider. Il prend le port en exclusivité : si le serveur le tient, « Libérer » l'écran dans l'onglet Afficheurs, ou arrêter le serveur. Un port occupé est réessayé 5 s : on peut enchaîner `agent-beacon afficheur liberer <port>` et `agent-beacon scenario -port <port> …` (le serveur ferme encore le port juste après avoir répondu), puis `agent-beacon afficheur reprendre <port>` à la fin. Un test vérifie que chaque scénario du dépôt se lit et que chaque instantané ne porte que des champs du protocole.
