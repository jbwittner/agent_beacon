# L'interface

Deux vues sur le serveur : une **page de suivi** dans le navigateur, qui sait aussi agir (autoriser, refuser, acquitter, pause, hooks, réglages), et une **[icône dans la barre des menus](#icône-de-barre-des-menus)** (demandes, alerte de quota, Pause).

Le serveur sert la **page de suivi** dans le navigateur, sur `http://127.0.0.1:7342/` (port réglable, [`web.port`](configuration.md#web--page-de-suivi)). Elle sert d'abord à **voir l'avancée de la refonte sur le PC**, avant que les écrans ne soient branchés : elle montre tout ce que le cœur sait, en direct, et s'enrichit à chaque étape (règle de la [feuille de route](../ROADMAP.md)).

![La page de suivi pendant la démonstration : file de notifications avec leur bouton Acquitter, pastilles d'agents, une permission avec son champ de message et ses boutons Autoriser une fois et Refuser, bouton Pause, trois sessions](interface/page-actions-demo.jpg)

![L'onglet En cours pendant la démonstration : alerte de quota orange dans la barre (Claude · 7 jours : 83 %), quotas de test de Claude et Copilot avec leurs jauges, deux sessions en cours avec les pastilles d'agents, une session au repos en dessous](interface/page-quotas-demo.jpg)

Depuis S10, elle montre les **textes calculés par le serveur** ([règles d'affichage](serveur.md#règles-daffichage)), les mêmes que sur les écrans : file de notifications triée avec « +N », libellés français, « depuis 3 min », durées, pastilles d'agents ; elle garde quelques valeurs brutes utiles au suivi (identifiants, heures). L'onglet Statut reste brut. Depuis S14, elle **agit** : voir [Actions](#actions) et leur [sécurité](#sécurité) ; l'onglet Afficheurs montre l'instantané du protocole que recevrait chaque écran (S11). Depuis S15, elle montre les afficheurs branchés, le journal récent et l'état de chaque source en clair avec sa raison ; depuis S16, elle **modifie la configuration** ([Réglages](#réglages)) ; depuis S17, elle montre les quotas (données de test avec `-demo`) et l'alerte de quota ; depuis S27, les quotas mesurés par le serveur, en détail et en graphes ([onglet Quotas](#onglet-quotas)) ; depuis S19, les fiches des écrans et leurs liaisons USB ([onglet Afficheurs](#onglet-afficheurs)).

## Ce qu'elle montre

Six onglets, chacun à son adresse (favori possible), tous en direct sauf Réglages (un formulaire ne bouge pas pendant la saisie) :

- **En cours** (`/`, par défaut) : ce que font les agents, demandes en attente, quotas et sessions.
- **Quotas** (`/quotas`) : les quotas de Claude et Copilot en détail, avec l'historique en graphes (voir [Onglet Quotas](#onglet-quotas)).
- **Statut** (`/statut`) : le serveur et ses sources.
- **Afficheurs** (`/afficheurs`) : une carte par **fiche d'écran** (`afficheurs.json`, reliée ou non : état, nom, rubriques et son modifiables, dernier instantané, aperçu), les ports série USB vus avec leur sort et leurs boutons, puis l'instantané du [protocole](../protocol/README.md) d'une fiche fictive « tout coché, 16 Kio » (voir [Onglet Afficheurs](#onglet-afficheurs)).
- **Journal** (`/journal`) : les 300 dernières lignes du journal du serveur, la plus récente en haut, poussées à chaque nouvelle ligne.
- **Réglages** (`/reglages`) : toute la configuration en formulaire, enregistrée et appliquée sans redémarrer quand c'est possible (voir [Réglages](#réglages)).

La barre des onglets annonce ce qui attend dans l'autre : à côté de « En cours », le nombre de demandes en attente (orange) ou, sans demande, de sessions en cours (vert) ; à côté de « Statut », un point rouge si une source est en erreur ou si un outil requis manque (pas pour une app Desktop absente, facultative) ; à côté de « Afficheurs », un point vert si un écran est relié (son nom en bulle d'aide). À droite de la barre, l'**alerte de quota** quand un quota passe le seuil (« Claude · 7 jours : 83 % », orange dès 80 %, rouge dès 95 %, les seuils des [règles d'affichage](serveur.md#règles-daffichage)) et le bouton **Pause** / **Reprendre**. Le bandeau de pause s'affiche sous la barre, sur tous les onglets. L'en-tête et la barre restent en haut de l'écran quand on fait défiler la page, comme la zone de retour des actions.

| Onglet | Partie | Contenu |
| --- | --- | --- |
| tous | En-tête | le hibou d'Agent Beacon (D83, aussi en favicon : `GET /favicon.svg`, SVG généré par le paquet `owl`, mis en cache un jour), version du serveur, état de la liaison avec le serveur (« en direct », ou « serveur injoignable » : la page se reconnecte seule) |
| En cours | Notifications | la file montrée aux afficheurs, la plus urgente d'abord : titre (« Autorisation demandée », « Question posée », « Échec », « Terminé »), session, outil, « à l'instant » / « depuis 3 min » / « il y a 5 min », heure, identifiant, bouton **Acquitter** ; « +N » ; les acquittées sur une ligne à part (leur demande reste en attente) |
| En cours | Demandes en attente | titre et identifiant (`claude-code/r1`, à donner à `./dev.sh decide`), session avec outil et origine, texte exact et description, boutons **Autoriser une fois** et **Refuser** (bien séparés) avec un champ « message joint au refus », ou « montrée seulement » (question, outil qui ne sait pas répondre), décision en cours, « depuis », secondes avant le délai (décomptées dans la page) |
| En cours | Quotas | une carte par abonnement **selon l'usage** : celui d'une session suivie ou d'une mesure (Claude et Copilot sans mesure encore : « En attente de données » ; un fournisseur désactivé, ou sans identifiants et jamais mesuré — Copilot est actif par défaut et facultatif —, n'a de carte que si une session l'utilise ; un autre fournisseur, sans mesure de quota prévue, n'a pas de carte ; aucun usage : une phrase le dit) : chaque fenêtre (« Session 5 h », « 7 jours », « Crédits du mois ») avec sa valeur, une jauge colorée selon le niveau (vert, orange dès 80 %, rouge dès 95 %, gris pour une mesure ancienne), « reset dans 2 h 14 », le compteur de crédits, la prochaine mesure ; « données de test » tant que ce ne sont pas de vraies mesures. Textes et niveaux des règles d'affichage, les mêmes que sur les écrans. Le titre « Quotas » mène à l'onglet Quotas. Mesures du serveur ([docs/sources.md](sources.md)) ; `-demo` publie des données de test qui passent par tous les niveaux |
| En cours | Sessions en cours, Sessions au repos | deux tableaux, pour lire d'un coup d'œil ce qui tourne : **en cours** les sessions qui travaillent ou attendent une réponse, avec dans le titre les **agents par abonnement**, un par abonnement utilisé par une session suivie, Claude, Copilot ou un autre fournisseur d'opencode (OpenAI, Gemini…), aucun d'office (pastilles du rond, qui comptent les mêmes sessions : Claude pour le quota Claude, Copilot pour les crédits GitHub Copilot, quel que soit le modèle choisi dans opencode) ; **au repos** celles au repos ou en échec, en retrait. Mêmes colonnes, alignées, chacun son tri et son filtre. Pour chaque session : « projet · titre », outil (« Claude · Desktop », « opencode » ; marque « autonome » pour `claude -p` et le SDK), état en clair (« Travaille », « Attend une réponse », « Au repos », « En échec »), modèle avec l'abonnement qui le paie (« claude-opus-5.5 · via Copilot » : un modèle Claude pris par opencode sur l'abonnement Copilot consomme les crédits Copilot), branche, « 84 846 tokens », début (avec le jour) et durée depuis, **dernière activité** (« il y a 3 min » et sa date : dernier message, réponse ou appel d'outil dans la session, donné par l'outil ; « (vue) » quand l'outil ne la donne pas et que c'est le dernier changement vu par le serveur, qui bouge à chaque redémarrage). Titre, modèle, branche, contexte, début et dernière activité viennent du transcript de Claude Code ou du service opencode ([docs/sources.md](sources.md#transcript)) |
| En cours | Détail d'une session | ouvert en cliquant le titre d'une session (lien `/?session=<id>#detail`, ligne marquée) ; il s'affiche juste sous les demandes en attente, avant les quotas et les tableaux, et la page y défile (sous l'en-tête collant) ; « Fermer » revient à `/`. Le dernier prompt, les 8 dernières actions (✓ réussie, ✗ en échec, … en cours, avec leur durée ; une durée qui court est comptée par `page.js` à partir de `data-debut`, pour que le morceau ne soit pas remplacé sous le pointeur ; « ? inachevée » pour un appel jamais terminé d'une session au repos), la liste de tâches de l'agent et sa progression (« 3/7 »), les sous-agents en cours, le mode (« plan », « éditions acceptées », « auto », « sans permission » en rouge), les fichiers touchés (nombre, 10 derniers, « +12 −3 ») et la dernière phrase de l'agent. Demandé à la source **seulement quand il est ouvert**, rafraîchi toutes les 2 s (flux `/events?session=<id>`, événement `detail`) ; « Session fermée » si elle a disparu, « Pas de détail pour cette source » pour une source qui n'en donne pas (Claude Code, opencode depuis S35 et la démo en donnent un). Ce qui est lu : [docs/sources.md](sources.md#transcript) |# L'interface
| Quotas | Claude, Copilot | voir [Onglet Quotas](#onglet-quotas) |
| Statut | Serveur | heure de démarrage, durée de marche, pid ; fichier de configuration lu (ou valeurs par défaut) et **toutes** les valeurs effectives ; fichier du journal ; outils suivis (Claude Code, opencode et leurs apps Desktop : trouvés, absents, ou absents mais facultatifs en gris, avec le chemin et quoi faire) ; hooks de Claude Code dans `~/.claude/settings.json` (**installés** en vert, **absents** en gris avec la commande pour les poser, **à revoir** en rouge : autre `beacon-hook`, délais anciens, entrées incomplètes ; relu à chaque affichage ; bouton **Installer**, **Réinstaller** ou **Retirer**, ce dernier après confirmation) ; icône de barre des menus (lancée, désactivée, introuvable : relu à chaque affichage, elle peut être lancée ou arrêtée depuis les Réglages) ; ressources ; pause ; **afficheurs** (« 1 relié (Rond du bureau) », « 2 reliés (A, B) », ou « aucun relié » avec sa raison : l'état de chaque port d'un modèle connu — « exclu », « aucun afficheur (pas de hello) », « libéré », « désactivé (displays.enabled) »… —, `afficheurs.json` à corriger, ou aucun port série USB d'un modèle connu). Ce que le serveur écrit dans son journal au démarrage, sans ouvrir le journal. Une clé de configuration ajoutée y apparaît seule ; les valeurs suivent les Réglages. |
| Statut | Sources | chaque source : état en clair (« démarrage », « branchée », « en erreur », « arrêtée »), depuis quand, **raison** (service opencode arrêté, `désactivée (opencode.enabled = false)`…), si elle sait répondre aux permissions. Une source désactivée reste dans la liste, arrêtée avec sa raison |
| Statut | Quotas | une ligne par planificateur de quotas, comme les sources : « mesure toutes les 10 min » et la prochaine mesure, « en attente après 429 jusqu'à 22:40 », « mesure suspendue : accès au trousseau refusé, autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled », « arrêtée : désactivée (quotas.copilot.enabled = false) », ou en `-demo` « données de test, aucune mesure » ; détail dans l'onglet Quotas |
| Statut | Reprise de beacon-host | seulement si le témoin `reprise-beacon-host.json` existe : date de la reprise, nombre de mesures reprises dans l'historique, état de Claude et de Copilot (repris, déjà présent, absent, illisible). Le témoin est lu une fois, au démarrage du serveur ; absent ou illisible, aucune ligne. |
| Afficheurs | Écrans | une carte par fiche d'`afficheurs.json` (voir [Onglet Afficheurs](#onglet-afficheurs)) |
| Afficheurs | Ports USB | les ports série USB relevés toutes les 10 s dans le registre : port, VID:PID, nom annoncé, modèle probable, **sort** (relié et à quel écran, attente du hello, aucun afficheur, exclu, inconnu, libéré, figé, perdu…, avec sa raison et depuis quand) et les boutons qui s'y appliquent ; les ports exclus pas branchés, avec **Autoriser** |
| Afficheurs | Fiche fictive « tout coché, 16 Kio » | réglages (toutes les rubriques du catalogue, réponses, sons, taille maximale), résumé de l'instantané (sessions, demandes, notifications envoyées et retirées pour tenir, octets sur 16 Kio), et l'instantané en JSON (quotas compris), replié |
| Journal | Journal | les dernières lignes (300 au plus, gardées en mémoire, le fichier n'est jamais relu), l'heure à part, la plus récente en haut ; les lignes d'erreur, de refus ou d'échec en rouge ; combien de lignes depuis le démarrage, et le fichier complet (`./dev.sh logs`). Le journal ne contient aucun secret (ni jeton, ni mot de passe, ni texte de commande) |
| Réglages | une section par groupe | chaque clé : nom, valeur (case à cocher, nombre borné, ou champ texte d'une entrée `préfixe = tokens` par ligne pour `context.windows`), **à chaud** ou **au redémarrage**, à quoi elle sert, bornes, défaut, « modifié » si elle s'en écarte ; bouton **Enregistrer** |

**Ressources** (onglet Statut, bloc Serveur) : ce que consomment le serveur et l'icône, une ligne par processus, par exemple « serveur (pid 123) : 0,1 % CPU · 14,2 Mo en moyenne sur 5 min (pic 16,0 Mo, actuel 14,1 Mo) ». Le processeur est le temps CPU consommé divisé par le temps écoulé sur la fenêtre (100 % = un cœur, comme `top`) ; la mémoire est la mémoire résidente (RSS), moyenne et pic des relevés. Relevés toutes les 10 s par `ps`, fenêtre glissante de 5 min : les premières minutes, la ligne dit la durée vraiment couverte (« sur 40 s »). Une icône relancée repart de zéro ; arrêtée ou désactivée, sa ligne dit « ne tourne pas ». Un relevé raté (ps absent) s'affiche en rouge. Rien n'est écrit sur disque. Voir [docs/serveur.md](serveur.md#ressources).

![Le détail d'une session pendant la démonstration : ligne de la session marquée, mode « auto », dernier prompt, cinq actions avec leur durée, tâches 2/4, un sous-agent, trois fichiers avec leurs +/− et la dernière phrase de l'agent](interface/page-detail-demo.jpg)

![L'onglet Journal pendant la démonstration : les dernières lignes, la plus récente en haut, l'alerte de quota rouge dans la barre](interface/page-journal-demo.jpg)

### Onglet Afficheurs

Depuis S19, chaque écran a sa **fiche** dans `afficheurs.json` ([docs/serveur.md](serveur.md#fiches-des-afficheurs)), créée à son premier `hello`. L'onglet en montre une carte par fiche, reliée ou non, les écrans reliés d'abord :

| Partie de la carte | Contenu |
| --- | --- |
| Titre | nom, état (**relié** en vert, **libéré**, **non relié** en gris), **Nouvel écran** pour une fiche créée par un hello depuis le démarrage et pas encore enregistrée depuis la page |
| Identité | modèle, identifiant (`rond-3c84a1f0`), firmware annoncés dans le dernier `hello` ; en orange, quand l'écran tourne un autre firmware que celui compilé sur ce poste pour son modèle : « Firmware … : celui compilé sur ce poste est …. Reflasher : `./dev.sh flash <modèle>` » ([firmware attendu](serveur.md#firmware-attendu)) |
| État | « relié par `/dev/cu.usbmodem101` depuis 10:42 », « libéré depuis 10:50 : `/dev/cu.…` n'est pas rouvert avant « Reprendre » ou un rebranchement », ou « vu hier 18:42 » (dernier hello), avec l'état du port s'il en a un (« perdu… », « figé, nouvel essai à … ») |
| Dernier instantané | « Dernier instantané : 3 412 octets sur 8 192 au plus · 2 éléments retirés (les moins prioritaires, comptés dans les « … de plus ») » ou « rien retiré » : la taille maximale est celle annoncée par l'écran, la réduction suit l'ordre du [protocole](../protocol/README.md) |
| Nom et rubriques | champ **Nom** (64 caractères au plus) et une case par rubrique du catalogue (Quotas, Courbes 24 h, Agents, Outils (onglets), Notifications, Demandes, Sessions, Détails) ; une rubrique que l'écran n'annonce pas est **grisée** (sans hello depuis le démarrage : celles que la fiche connaît) ; bouton **Enregistrer** : la fiche est réécrite et la liaison envoie aussitôt un instantané avec les nouvelles rubriques (sans recommencer à `seq` 1). Une rubrique nouvellement annoncée par un firmware mis à jour reste décochée jusqu'à ce qu'on la coche |
| Son | case **Sonner aux notifications**, cochée par défaut : décochée puis **Enregistrer**, l'écran ne sonne plus (champ `muet` de la fiche, le serveur laisse `sound` vide ; aucun firmware à changer), il avertit encore à l'œil (bord pulsé du CrowPanel, notification plein écran du rond) ; grisée quand le `hello` de l'écran annonce qu'il ne sonne pas. Fiche non modifiable : « Son : ☑ sonne » ou « ☐ coupé » |
| Boutons | **Libérer** (relié : liaison fermée, port non rouvert avant « Reprendre » ou un rebranchement — pour flasher sans arrêter le serveur), **Reprendre** (libéré), **Oublier** (après confirmation : fiche supprimée, recréée au prochain hello avec les valeurs par défaut) |
| Aperçu de l'instantané | replié : les réglages et l'instantané que reçoit cet écran (relié : rubriques de la fiche et de son hello, sa taille, réponses et sons) ou recevrait d'après sa fiche (16 Kio, réponses et sons par défaut, que son hello précisera), en JSON ; `GET /api/instantane?ecran=<id>` le donne tel qu'envoyé |

Les boutons des ports :

| Bouton | Quand | Effet |
| --- | --- | --- |
| **Ne jamais ouvrir** | port `/dev/cu.*` d'un VID:PID connu ou de `usb_en_plus`, pas exclu | ajouté à `ports_exclus` : jamais ouvert (une autre carte ESP32, par exemple) ; une liaison en cours est fermée dans la seconde |
| **Autoriser** | port exclu, branché ou non | retiré de `ports_exclus` |
| **Essayer ce port** | port `/dev/cu.*` d'un VID:PID inconnu, après confirmation | VID:PID ajouté à `usb_en_plus` : ses ports sont ouverts (DTR et RTS bas, rien écrit avant un `hello` valide) |
| **Réessayer** | port sans hello en 45 s, refusé (protocole, identifiant déjà relié), perdu, figé ou d'ouverture impossible | nouvel essai tout de suite, sans attendre un rebranchement ou le délai |
| **Reprendre** | port « libéré » (par `./dev.sh flash`, `agent-beacon afficheur liberer` ou Libérer), même sans écran reconnu derrière (firmware d'essai, carte qui démarre) | rouvre le port |

Un [simulateur d'afficheur](afficheurs/commun.md#simulateur-console) en marche (`./dev.sh sim`) a sa ligne dans les ports, avec son pty (`/dev/ttys012`), VID:PID « pty », appareil « simulateur <nom> » et modèle « simulateur » : il est ouvert comme un port connu, « Ne jamais ouvrir » l'exclut comme une carte, et sa fiche se crée à son premier `hello` comme celle d'un vrai écran.

Le morceau arrive par le flux comme les autres onglets (états, tailles et aperçus changent), mais `page.js` ne le remplace pas tant qu'une fiche est **modifiée** : un nom ou une case qui diffère de ce que le serveur a rendu (remettre la valeur d'avant lève la suspension). La saisie n'est jamais remplacée sous les doigts ; pendant ce temps, un bandeau sous la barre dit « Mise à jour de l'onglet suspendue : fiche non enregistrée ». Une action sur la carte (Enregistrer, Libérer, Reprendre, Oublier) qui aboutit, ou qui répond 404 (fiche disparue) ou 409 (fichier changé), lève la suspension pour cette carte : elle est remplacée au rendu suivant (15 s au plus). Une fiche qui disparaît de la page ne bloque plus rien. Les aperçus ouverts restent ouverts d'un rendu à l'autre.

La page détient la **version** d'`afficheurs.json` qu'elle affiche (empreinte du contenu modifiable à la main ; un hello qui met à jour modèle, firmware et dernière vue d'un écran connu ne la change pas, le premier hello d'un nouvel écran, qui crée sa fiche, si), jointe à chaque action et remplacée après chaque action réussie comme à chaque rendu non suspendu. Si le fichier a changé depuis l'affichage (édition à la main, ou fiche d'un nouvel écran créée pendant une saisie), l'action répond **409** sans rien écrire (« afficheurs.json a changé depuis l'affichage de la page (édition à la main ou nouvel écran) : recharge la page »). Un fichier **invalide** est signalé en haut de l'onglet (« afficheurs.json est à corriger : … ; aucun port ouvert, liaisons fermées ») : formulaires et boutons disparaissent et toute action est refusée (409) pour ne jamais écraser le fichier de l'utilisateur ; corrigé, tout reprend dans les 10 s.

![L'onglet Afficheurs pendant la démonstration, sans écran relié : deux fiches non reliées (CrowPanel salon, Rond du bureau) avec leur dernière vue, le champ Nom, les rubriques cochées (Sessions grisée sur le rond, qui ne l'annonce pas), Enregistrer et Oublier, l'aperçu replié ; puis le port USB du rond, exclu, avec Autoriser ; puis la fiche fictive « tout coché, 16 Kio »](interface/page-afficheurs-demo.jpg)

### Onglet Quotas

Depuis S27, l'onglet **Quotas** (`/quotas`, entre En cours et Statut) montre en haut la **période des graphes**, puis une carte par fournisseur, Claude et Copilot toujours (un autre fournisseur seulement s'il a une mesure) :

- le **statut en clair** : « À jour », « Périmé » (mesure plus vieille que [`quotas.stale_min`](configuration.md), valeurs gardées et grisées), « En attente de données », ou ce qu'il faut faire : « Jeton expiré : lance claude dans un terminal (Claude Desktop ne le renouvelle pas) » (avec « , dernière mesure gardée » et badge gris quand une mesure existe : En cours la montre avec l'avertissement orange « Jeton expiré · lance claude » et son âge), « Accès refusé : reconnecte Copilot dans opencode », « Identifiants introuvables : connecte-toi à Claude Code » (badge gris : un abonnement facultatif n'est pas une erreur), « Accès au trousseau refusé : autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled » (fenêtre d'autorisation de macOS refusée ou sans réponse : nouvelle demande dans 30 min au plus tôt), « Désactivé dans les réglages » avec la clé (`quotas.claude.enabled`) — désactivé, ni intervalle ni prochaine mesure ;
- l'heure de la **mesure** et son âge, la **prochaine mesure** (« dans 8 min », « en cours ») ;
- chaque **fenêtre** : pourcentage, jauge colorée selon le niveau, compteur de crédits, réinitialisation en durée et en date (« reset dans 1 h 30 · 11:30:00 ») ;
- l'**origine des identifiants** (trousseau macOS, fichier d'opencode ; jamais leur contenu), l'**intervalle** (« toutes les 10 min ») et l'attente après un 429 en cours ;
- le **dernier incident** (date, texte, réessai prévu), gardé après une réussite, puis caché quand il a plus de 24 h et qu'une mesure a réussi depuis (le fichier d'état le garde) ;
- le **graphe** de l'historique, sous le détail, sur toute la largeur de la carte, sur la période choisie : Claude (courbes « 5 h » et « 7 jours »), Copilot (« crédits du mois »), seuils à 80 et 95 % en pointillés, une couleur par fenêtre en clair comme en sombre. Le bord droit est la minute qui suit : une mesure toute fraîche est déjà sur la courbe et dans la légende. Il reste visible quand la mesure échoue ou que le fournisseur est désactivé (l'historique est gardé). Une mesure manquée de plus de 45 min laisse un trou dans la courbe.

**Période des graphes** : une rangée de boutons **35 j · 7 j · 48 h · 24 h · 3 h · 1 h**, la même période pour les deux graphes, **7 j par défaut**. Chaque bouton est un simple lien `/quotas?periode=<valeur>` (`35j`, `7j`, `48h`, `24h`, `3h`, `1h`) habillé en bouton, celui de la période affichée marqué (`aria-current="page"`) : changer de période recharge la page, le serveur ne dessine que la période choisie, l'adresse se garde en favori, aucun JavaScript de plus. Valeur absente ou inconnue : 7 j, sans erreur. Le flux de la page porte la période (`sse-connect="/events?periode=24h"`) pour que le morceau `quotas-detail` reste sur la période choisie ; les autres morceaux, et les autres onglets, n'en dépendent pas ; le lien « Quotas » de la barre ouvre 7 j. Titres : « 35 derniers jours », « 7 derniers jours », « 48 dernières heures », « 24 dernières heures », « 3 dernières heures », « Dernière heure ». Les graduations suivent la période : un pas pris dans une liste fixe (10 min, 15 min, 30 min, 1 h, 3 h, 6 h, 12 h, 1 jour, 2 jours, 7 jours), le plus petit qui laisse au moins 112 px (unités du dessin, 1200 de large, 1128 de tracé) d'une graduation à l'autre — 1 h : toutes les 10 min ; 3 h : 30 min ; 24 h : 3 h ; 48 h : 6 h ; 7 j : 1 jour ; 35 j : 7 jours —, aligné sur l'horloge locale ; étiquettes « 14:00 » sous la journée (« mer. 09 » sur un minuit), « mer. 09 » par jour jusqu'à 7 j, « 09/12 » au-delà. Le reste ne change pas : 600 points au plus par courbe, trous, seuils, légende à la dernière mesure. Sur 1 h, Claude n'a qu'environ 6 points (une mesure toutes les 10 min).

Les données de test (`-demo`) sont marquées « données de test » ; leur historique est calculé en mémoire au démarrage, jamais écrit. L'onglet est un morceau du flux comme les autres (événement `quotas-detail`), rendu à chaque changement du cœur et toutes les 15 s ; ses dates sont à la minute et ses graphes s'arrêtent à la minute : il n'est renvoyé que si la minute ou les mesures changent. Il ne lit que le cœur et le détail des planificateurs : le code des Quotas n'ajoute aucune lecture de la configuration, et le détail ne doit jamais attendre la configuration vive (l'enregistrement des réglages tient son verrou pendant qu'un planificateur publie).

![L'onglet Quotas pendant la démonstration : carte Claude « À jour » avec mesure, prochaine mesure, fenêtres 5 h et 7 jours, origine et intervalle, et la rangée des périodes (7 j choisi), le graphe des 7 derniers jours avec les deux courbes et les seuils ; carte Copilot avec les crédits du mois et son graphe sur la même période](interface/page-quotas-detail-demo.jpg)

### Dates, tri et filtre

Depuis S18 :

- **Dates** : une heure seule (« 22:31:14 ») est d'aujourd'hui ; sinon le jour est dit : « hier 22:31 », « lun. 22:31 » dans la semaine, « 7 déc. 22:31 » plus loin, « 31 déc. 2025 » une autre année. La date complète (« mardi 8 décembre 2026 à 22:31:14 ») s'affiche au survol. Le texte est calculé par le serveur, à l'heure locale, et suit le passage de minuit au rendu suivant.
- **Tri** : un clic sur un en-tête marqué ↕ trie la colonne (▲ croissant), un deuxième l'inverse (▼), un troisième revient à l'ordre du serveur. Les dates et les nombres se trient sur leur valeur (heure exacte, tokens, délai), pas sur le texte affiché ; les notifications se trient par urgence. Le choix est gardé pour l'onglet du navigateur (`sessionStorage`) et réappliqué à chaque mise à jour en direct.
- **Filtre** : le champ « Filtrer » de chaque tableau (notifications, demandes, sessions, sources, ports, journal) cache les lignes qui ne contiennent pas **tous** les mots tapés, sans tenir compte des accents ni des majuscules ; « 2 / 3 » dit combien restent. Le texte tapé et le curseur restent en place pendant les mises à jour.

Tri et filtre sont de la présentation, faits dans la page (`page.js`) : aucune règle d'affichage n'y est recopiée, le serveur donne les clés de tri (`data-tri`).

![Les sessions triées par contexte décroissant (▼) et filtrées sur « claude » (2 / 3), avec la question en attente et sa notification au-dessus](interface/page-tri-demo.jpg)

## Démonstration

```bash
./dev.sh run -demo
```

lance le serveur au premier plan avec une **source de démonstration** : elle joue en boucle (un tour par minute environ) un scénario inventé, avec des sessions Claude Code et opencode qui démarrent, attendent, finissent ou échouent, une permission et une question qui apparaissent puis sont répondues « ailleurs ». Elle publie aussi des **quotas de test** (marqués « données de test ») dont la fenêtre 7 jours de Claude passe à chaque tour par normal, alerte (83 %) et critique (96 %) : l'alerte de la page et la couleur de l'icône se voient sans vraie mesure. La démo n'est jamais lancée par le service, et une décision qu'on lui confie n'exécute rien.

Le service installé tient le verrou : pour la démo, l'arrêter d'abord (`./dev.sh uninstall`, puis `./dev.sh install` pour le remettre), sinon `run` refuse de démarrer.

## Fonctionnement

```mermaid
sequenceDiagram
    participant N as Navigateur
    participant P as Page (internal/web)
    participant C as Cœur
    N->>P: GET / (ou /quotas, /statut, /afficheurs, /journal, /reglages)
    P-->>N: page complète (onglet rendu en HTML, jeton de la page)
    N->>P: GET /events (SSE)
    P-->>N: event: onglets, notifications, quotas, quotas-detail, demandes, encours, detail, statut, afficheurs, journal
    loop à chaque changement du cœur, ligne du journal, port USB, et toutes les 15 s
        C-->>P: changement (Subscribe)
        P-->>N: seulement les morceaux qui ont changé
    end
    N->>P: POST /action/decision (bouton, jeton de la page)
    P->>C: Decide
    P-->>N: « Demande refusée. » (zone de retour)
    C-->>P: changement
    P-->>N: event: demandes (la demande a disparu)
```

- Le serveur rend le HTML avec `html/template` ; la page le reçoit par **htmx** et son **extension SSE** (`hx-ext="sse"` et `sse-connect="/events"` sur la page, `/events?periode=…` sur l'onglet Quotas, `sse-swap` sur chaque zone : barre, notifications, quotas, détail des quotas, demandes, sessions, statut, afficheurs, journal), qui remplacent chaque zone et se reconnectent seuls. Un morceau identique au dernier envoyé sur le flux n'est **pas renvoyé** : les boutons d'une demande ne sont remplacés que si elle change (un bouton remplacé sous le pointeur perdrait le clic). `page.js` affiche l'état de la liaison, décompte le délai des demandes chaque seconde (heure limite donnée par le serveur, `data-fin`), garde le curseur dans le champ de message pendant un remplacement (le champ lui-même est gardé par `hx-preserve`), efface les retours d'action réussis après 8 s, et trie et filtre les tableaux ([plus haut](#dates-tri-et-filtre)). Aucune règle d'affichage dans le navigateur.
- La page est rendue à chaque changement du cœur, à chaque ligne du journal, à chaque changement des ports USB ou des réglages, et toutes les 15 s (durées, « depuis 3 min », durée de marche) ; sans rien de neuf, un commentaire garde la liaison. Le flux JSON (`/api/events`) n'envoie que l'état qui a changé.
- Tout est embarqué dans le programme (`go:embed`) : aucun CDN, la page marche hors ligne. htmx **2.0.11** et htmx-ext-sse **2.2.4** sont copiés du registre npm, versions figées, empreintes vérifiées et notées dans [`static/vendor/README.md`](../server/internal/web/static/vendor/README.md) (avec la façon de les mettre à jour) ; un test fige leur SHA-256.

| Route | Réponse |
| --- | --- |
| `GET /` | la page, onglet En cours |
| `GET /quotas` | la page, onglet Quotas ; `?periode=` (`35j`, `7j`, `48h`, `24h`, `3h`, `1h`) : période des graphes (7 j par défaut, valeur inconnue : 7 j) |
| `GET /statut` | la page, onglet Statut |
| `GET /afficheurs` | la page, onglet Afficheurs |
| `GET /journal` | la page, onglet Journal |
| `GET /reglages` | la page, onglet Réglages (formulaire, hors du flux) |
| `GET /etat` | tous les morceaux à la suite (HTML, pour le débogage) |
| `GET /events` | flux SSE : `onglets` (barre, alerte de quota et pause), `notifications`, `quotas`, `quotas-detail` (onglet Quotas, à la période de `?periode=`, 7 j sans elle), `demandes`, `encours` (sessions), `detail` (panneau de la session de `?session=`, vide sans elle ; avec elle, le flux se rend aussi toutes les 2 s), `statut`, `afficheurs`, `journal`, chacun seulement s'il a changé ; chaque page ne remplace que les siens (`sse-swap`) |
| `GET /static/…` | feuille de style et script de la page |
| `GET /api/etat` | l'état du cœur en JSON (le `Snapshot` du paquet `core` : pause, sources, sessions, demandes, notifications, quotas, au premier niveau), `displays`, les écrans vus sur un port (`id`, `name`, `model`, `state` en français, `port`), et `resources`, la consommation de chaque processus (`ressources.Stat` : pid, CPU moyen en %, RSS actuel, moyen et pic en octets, durée couverte), et `quota_alert`, le quota le plus proche de sa limite s'il passe le seuil (`display.Alert` : `level` `warning` ou `critical`, `provider`, `window`, `percent`, `text` « Claude · 7 jours : 96 % », `test` ; absent sinon), pour les clients locaux |
| `GET /api/events` | flux SSE, événement `etat` : le même JSON sur une ligne, à chaque changement (la consommation y est celle du moment de l'envoi, elle ne déclenche pas d'envoi) |
| `GET /api/instantane?ecran=<id>` | l'instantané du protocole que reçoit l'écran `<id>` (ou recevrait d'après sa fiche), sur une ligne, tel qu'envoyé sur la liaison ; écran sans fiche ni liaison : 404 ; sans paramètre : celui d'une fiche fictive « tout coché, 16 Kio » |
| `POST /hook/claude` | **jeton local** : un événement de hook de Claude Code relayé par `beacon-hook` ; la réponse est ce que le hook recopie (voir [docs/sources.md](sources.md#claude-code)) |
| `POST /api/decision` | **jeton local** : une décision `{"request_id","answer","message","from"}` (`agent-beacon decide`) ; `{"ok":true}`, ou `{"error":"…"}` avec 404 (demande inconnue), 409 (décision en cours, question, pause), 400 (réponse invalide), 502 (l'outil ne l'a pas appliquée) |
| `POST /api/dismiss` | **jeton local** : un acquittement `{"id"}` (`agent-beacon dismiss`) ; `{"ok":true}`, ou 404 (notification inconnue ou déjà levée) |
| `POST /api/pause` | **jeton local** : `{"paused": true}` ou `false`, avec `"from"` facultatif pour le journal (l'icône, `agent-beacon pause on\|off`) ; `{"ok":true,"paused":…}`, ou 400 sans valeur |
| `POST /api/afficheur` | **jeton local** : `{"op": "liberer" ou "reprendre", "port": "/dev/cu.…"}` (`./dev.sh flash`, `agent-beacon afficheur`) ; `{"ok":true}`, 400 si la demande est illisible, sans port ou d'`op` inconnue, 404 si le port n'est pas dans le relevé (le message le nomme) ou n'était pas libéré, 503 sans gestionnaire d'afficheurs |
| `POST /action/decision`, `/action/dismiss`, `/action/pause`, `/action/hooks`, `/action/config`, `/action/afficheur` | **jeton de la page**, boutons de la page (voir [Actions](#actions)) ; réponse : un morceau HTML pour la zone de retour |

## Actions

Depuis S14, la page agit sur le serveur, comme le feront les afficheurs :

| Bouton | Où | Effet |
| --- | --- | --- |
| **Autoriser une fois** | demande en attente (permission d'un outil qui sait répondre) | décision `allow_once` ; le message éventuel n'est pas transmis |
| **Refuser** | même ligne, bien séparé | décision `deny`, avec le **message** du champ s'il est rempli (1 000 caractères au plus), que l'agent reçoit (Claude Code et opencode le recopient) |
| **Acquitter** | chaque notification | une fin disparaît ; une permission ou une question disparaît des afficheurs **sans être refusée** (la demande reste en attente, décidable) |
| **Pause** / **Reprendre** | barre des onglets | plus aucune décision acceptée (d'où qu'elle vienne), la surveillance continue ; bandeau sur tous les onglets |
| **Installer** / **Réinstaller** / **Retirer** | onglet Statut, ligne des hooks de Claude Code | comme `./dev.sh hooks install` / `uninstall` : `~/.claude/settings.json` modifié, autres hooks intacts, sauvegarde dans le cache ; retirer demande confirmation |
| **Enregistrer** | onglet Réglages | `config.json` réécrit d'un coup et appliqué (voir [Réglages](#réglages)) |

Le résultat s'affiche sous la barre des onglets (« Demande refusée, avec le message. », ou pourquoi pas : « En pause : aucune décision acceptée », « Demande inconnue ou déjà retirée ») ; l'état lui-même arrive par le flux SSE. Une question (`AskUserQuestion`, plan à approuver, formulaire opencode) n'a pas de boutons : on y répond dans l'outil. « Toujours autoriser » n'existe nulle part. Les boutons de l'onglet Afficheurs (Enregistrer une fiche, Libérer, Reprendre, Oublier, Ne jamais ouvrir, Autoriser, Essayer ce port, Réessayer, Reprendre un port libéré) sont décrits [plus haut](#onglet-afficheurs).

## Réglages

Depuis S16, l'onglet **Réglages** montre toutes les clés de [`config.json`](configuration.md) en formulaire, une section par groupe, avec pour chacune son aide, ses bornes, sa valeur par défaut et si elle s'applique **à chaud** ou **au redémarrage**.

![L'onglet Réglages : sections Journal, Demandes, Page de suivi, Icône, Notifications, chaque clé avec sa valeur, son badge « à chaud » ou « au redémarrage », son aide, ses bornes et « modifié » quand elle s'écarte du défaut](interface/page-reglages-demo.jpg)

À l'**Enregistrer** :

1. Le serveur relit `config.json` et compare son empreinte à celle de l'ouverture de la page : un fichier modifié à la main entre-temps n'est **jamais écrasé** (« Rien enregistré : config.json a changé depuis l'ouverture de la page : recharger la page avant d'enregistrer »).
2. Chaque valeur est vérifiée comme le fichier au démarrage (nombre entier, bornes, `web.port` 0 ou 1024 à 65535) ; une seule refusée et **rien n'est écrit** (« Rien enregistré : logs.keep : 99 hors de 1 à 20 »). Le navigateur vérifie déjà les bornes, le serveur reste seul juge.
3. Le fichier est écrit d'un coup (fichier temporaire synchronisé puis renommé, droits gardés, lien symbolique suivi), avec **seulement les clés qui diffèrent du défaut**.
4. Chaque clé changée est appliquée tout de suite quand c'est possible : taille et nombre des fichiers du journal, délai des demandes (les demandes déjà ouvertes gardent le leur), notifications, icône lancée ou arrêtée, source opencode arrêtée (ses sessions oubliées, ses demandes oubliées sans décision) ou relancée, table des tailles de contexte (prochain rendu, prochain instantané). `web.port` attend le redémarrage du serveur (`./dev.sh restart`) : la page elle-même changerait d'adresse.

Le retour dit ce qui a été enregistré, ce qui attend le redémarrage, et ce qui reste à faire : un délai des demandes changé laisse les hooks de Claude Code à l'ancien délai, à réinstaller depuis l'onglet Statut. Un fichier modifié à la main est pris en compte au prochain enregistrement depuis la page, ou au redémarrage.

## Sécurité

- Le serveur n'écoute que sur `127.0.0.1` : rien n'est joignable depuis le réseau. Les routes `/api/…` sont soumises aux mêmes règles que la page.
- L'en-tête `Host` doit être `127.0.0.1:<port>` ou `localhost:<port>` ; sinon, réponse 421 et une ligne au journal. Un site tiers qui ferait pointer son nom sur `127.0.0.1` (DNS rebinding) ne peut donc rien lire des sessions.
- Seules `GET` et `HEAD` sont acceptées (405 sinon, `OPTIONS` compris : aucun préflight CORS ne passe), sauf sur les routes à jeton et les actions de la page. Aucun en-tête CORS : un autre site ouvert dans le navigateur ne peut pas lire les réponses.
- **Jeton local** : `POST /hook/claude`, `POST /api/decision`, `POST /api/dismiss`, `POST /api/pause` et `POST /api/afficheur` exigent `Authorization: Bearer <jeton>` (comparé en temps constant ; 401 sinon). Le jeton, 32 octets tirés au hasard à chaque démarrage, n'existe que dans la mémoire du serveur et dans `acces.json` (dossier de cache, droits 0600, refusé à la lecture s'il est plus ouvert), écrit seulement une fois le port pris par le serveur (sinon il partirait chez le programme qui tient le port) et retiré à l'arrêt. Ces routes refusent aussi toute requête qui porte un en-tête `Origin` (403) — un navigateur en met un à chaque POST — et tout corps qui n'est pas du JSON (415). Un site tiers ne peut donc ni lire le jeton ni déclencher une action.
- **Actions de la page** (boutons, `POST /action/…`) : chacune exige, et chaque condition seule suffit à refuser (403, rien n'est exécuté, une ligne au journal) :
  - l'en-tête `Origin` de la page elle-même, `http://127.0.0.1:<port>` ou `http://localhost:<port>` exactement : un navigateur le met à toute requête POST et un site ne peut pas le falsifier (absent, `null`, autre site, autre port : refusé) ;
  - `Sec-Fetch-Site: same-origin` quand le navigateur l'envoie (`cross-site`, `same-site` : refusé) ;
  - le **jeton de la page** dans l'en-tête `X-Beacon-Token`, comparé en temps constant : 32 octets tirés au hasard à chaque démarrage, **distinct** du jeton d'`acces.json`, il n'est écrit que dans la page complète (attribut `hx-headers` du `<body>`, que htmx ajoute à chaque action), jamais dans les morceaux poussés, `/api/etat` ni aucun fichier. Un autre site ne peut pas le lire (Host vérifié, aucun CORS, pas de cadre : `frame-ancestors 'none'`) et un formulaire d'un autre site ne peut pas poser d'en-tête ;
  - un corps de formulaire (`application/x-www-form-urlencoded`, 16 Kio au plus ; 415 sinon).

  Un site tiers ouvert dans le navigateur ne peut donc déclencher aucune action, réglages compris ; chaque cas est un test de `internal/web` (autre origine, origine nulle, sans origine, autre port local, `Sec-Fetch-Site` inter-sites, sans jeton, faux jeton, jeton d'`acces.json`, JSON, texte brut, Host d'un autre nom, préflight). Le jeton de la page n'ouvre pas les routes à jeton local, ni l'inverse.
- Politique de contenu stricte (`default-src 'self'`, pas de script en ligne, pas de cadre), que htmx respecte : il est configuré sans `eval` (`allowEval: false`, donc pas de `hx-on` ni d'expressions `js:`), sans balise script dans le HTML reçu, sans style en ligne, et seulement vers le serveur lui-même (`selfRequestsOnly`), `nosniff`, aucun référent, rien en cache.
- Le texte des demandes (une commande peut contenir un secret) n'est affiché que sur cette page locale, échappé, jamais journalisé.
- Les valeurs envoyées par les boutons (`hx-vals` : identifiant d'une notification, chemin d'un port, écran, pause, hooks) sont un objet JSON construit par le serveur (`json.Marshal`, fonction `vals` des gabarits), jamais assemblé dans le gabarit : un identifiant contenant `"` ne peut pas ajouter de clé.

## Icône de barre des menus

Le hibou d'Agent Beacon (D83) dans la barre des menus de macOS, en gabarit teinté par le système en clair comme en sombre : silhouette pleine, yeux en anneau (une seule teinte, net, 3 px par pixel du dessin). À côté de lui, le **nombre de demandes en attente** (rien quand il n'y en a pas). Quand un quota passe le seuil d'alerte, le hibou **s'allume** : orange dès 80 %, rouge dès 95 % (niveau donné par le serveur, `quota_alert` de `/api/etat` : l'icône ne recalcule aucun seuil), puis redevient un gabarit sans alerte. Son menu :

| Ligne | Contenu |
| --- | --- |
| Demandes | « Aucune demande en attente », « 2 demandes en attente », ou « Serveur injoignable » quand la liaison est perdue (elle se refait seule) |
| Sessions | nombre de sessions suivies |
| Sources | chaque source et son état en clair (« demo branchée », « opencode arrêtée »…) |
| Afficheurs | « Afficheur : Rond du bureau relié », « Afficheurs : 2 reliés (A, B) » ou « Aucun afficheur relié » ; cachée quand le serveur est injoignable. Lue dans `displays` de `/api/etat` (seuls les écrans à l'état « relié » comptent) |
| Pause | « En pause : aucune décision acceptée », seulement en pause |
| Quotas | sous une barre de séparation, titre « Quotas » puis **tous les quotas**, une ligne par fenêtre de chaque fournisseur suivi, dans l'ordre Claude, Copilot, puis les autres (8 lignes au plus) : « Claude · Session 5 h : 31 % », « ⚠ Copilot · Crédits du mois : 83 % (4 980 / 6 000) ». « ⚠ » dès 80 % ; « (périmé) » pour une mesure ancienne ; « (test) » pour les données de `-demo` ; « — » pour une fenêtre absente (jamais 0 %) ; une seule ligne pour un fournisseur illisible ou désactivé (« Claude : jeton expiré, lance claude dans un terminal » — après les lignes de la dernière mesure, gardée, s'il y en a une —, « Copilot : accès refusé, reconnecte opencode », « Claude : accès au trousseau refusé, autorise agent-beacon sur le Mac », « Copilot : désactivé »). Textes et niveaux écrits par le serveur (`quota_lines` de `/api/etat`, règles d'affichage) : l'icône ne recalcule rien. La couleur de l'icône et la bulle d'aide gardent le quota le plus proche de sa limite (`quota_alert`) ; il n'y a plus de ligne d'alerte à part |
| Mettre en pause / Reprendre | met le serveur en pause (plus aucune décision acceptée, d'où qu'elle vienne ; la surveillance continue) ou la lève ; inactive tant que le serveur est injoignable, absente sans fichier d'accès |
| Ouvrir la page de suivi | ouvre `http://127.0.0.1:7342/` dans le navigateur par défaut |
| Quitter Agent Beacon | arrête le serveur, donc l'icône ; le service n'est pas relancé avant la prochaine ouverture de session (ou `./dev.sh restart`) |

```mermaid
flowchart LR
    L["launchd"] --> S["agent-beacon<br/>Go pur"]
    S -->|lance, relance si plantage,<br/>arrête avec lui| M["beacon-menubar<br/>cgo + AppKit"]
    M -->|GET /api/events| S
    M -->|Pause : POST /api/pause<br/>jeton d'acces.json| S
    M -->|Quitter : SIGTERM au parent| S
    M -->|open| N["navigateur<br/>page de suivi"]
```

- **Programme à part**, `beacon-menubar` (module Go [`menubar/`](../menubar/), [`fyne.io/systray`](https://github.com/fyne-io/systray), cgo et AppKit), pour que le serveur reste en Go pur, sans dépendance : un plantage d'AppKit n'emporte pas le serveur. Choix tiré de l'[essai](essais/barre-menus.md). `./dev.sh build` compile les deux programmes (l'icône demande les outils en ligne de commande Xcode ; sans eux, le serveur est compilé seul) et `./dev.sh install` les copie côte à côte.
- **Lancement** : le serveur cherche `beacon-menubar` à côté de son propre programme, le lance avec l'adresse de sa page (`-url`), son pid (`-parent`) et le chemin de son fichier d'accès (`-acces`, seulement s'il a été écrit), recopie sa sortie dans le journal (lignes `icône : …`), le relance après 1 s, 2, 4… jusqu'à 1 min s'il s'arrête sur une erreur, et lui envoie SIGTERM en s'arrêtant (SIGKILL 3 s plus tard s'il ne sort pas). Une icône qui sort avec le code 0 n'est pas relancée. Désactivable par [`menubar.enabled`](configuration.md#menubar--icône-de-barre-des-menus), y compris en marche depuis les Réglages (l'icône est alors arrêtée, ou lancée).
- **Lecture** : l'icône suit `GET /api/events` (le même état que la page, en JSON) et se reconnecte seule (1 s, puis jusqu'à 10 s).
- **Pause** : action à jeton, comme `agent-beacon decide`. À chaque clic, l'icône relit le fichier d'accès donné par `-acces` (`acces.json`, avec les mêmes refus que le serveur : lien, autre propriétaire, droits plus ouverts que 0600, adresse hors de `127.0.0.1`, jeton mal formé ; relu à chaque fois car un serveur relancé change de jeton) et envoie `POST /api/pause` avec `Authorization: Bearer <jeton>`, sans en-tête `Origin`. Le nouvel état revient par le flux. Sans `-acces` (icône lancée à la main sans lui), pas d'entrée Pause.
- **Quitter** sans action HTTP : l'icône envoie SIGTERM à son parent, seulement s'il est bien le serveur donné par `-parent` ; lancée à la main, elle ne quitte qu'elle-même (« Quitter l'icône »). Une route HTTP d'arrêt sans jeton serait déclenchable par n'importe quel site ouvert dans le navigateur.
- Coût mesuré à l'essai : ~17 Mo de mémoire en plus, 0 % de CPU au repos.
