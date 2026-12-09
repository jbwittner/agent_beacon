# S19 — Fiches d'écrans, protocole revu, liaison USB

Session S19 de la [feuille de route](../../../ROADMAP.md) (étape 4), F41, F44, F45 de la [conception de la refonte](2026-12-07-refonte-agent-beacon-design.md). Protocole actuel : [`protocol/README.md`](../../../protocol/README.md), paquet `server/internal/protocol`.

## Intention

Le serveur sait construire l'instantané d'un écran (S11) mais ne parle encore à aucun : S19 branche la liaison USB. En chemin, l'auteur revoit le principe : au lieu que le serveur coupe l'instantané selon des capacités figées par modèle, **chaque écran a sa fiche**, créée à son premier branchement, où l'on choisit **quelles rubriques lui envoyer** ; le serveur envoie ces rubriques **entières, déjà conclues et triées**, et l'écran affiche ce qu'il peut. Un nouvel écran ne demande aucun code serveur : il se présente, sa fiche apparaît.

## Décidé avec l'auteur

- Les **conclusions restent côté serveur** (niveaux, priorités, textes français, durées) : mêmes règles partout.
- Plus de coupe par modèle : le serveur envoie **tout ce qui est coché**, trié par priorité ; l'écran tronque à sa police.
- **Une fiche par écran**, identifiée par un **identifiant unique** annoncé dans le `hello`, **créée au premier `hello`** avec des valeurs par défaut, réglable **à chaud** depuis la page (cases des rubriques, nom), oubliable.
- Le serveur **respecte la taille maximale** annoncée par l'écran : au-delà, il retire d'abord le moins prioritaire.
- Découpage : d'abord le protocole revu et les fiches (testables sans carte), puis le transport USB.

## Objectifs

- Protocole v1 **révisé** (aucun afficheur ne le parle encore : pas de version 2) : `hello` avec `id`, rubriques affichables et taille maximale ; instantané limité aux rubriques cochées ; réduction par priorité.
- Fiches dans `afficheurs.json`, gérées depuis l'onglet Afficheurs.
- Liaison USB série : détection, ports exclus jamais ouverts, rien écrit avant un `hello` reconnu, instantanés, `decision` / `dismiss`, carte figée, débranchement, libération du port ; **plusieurs écrans à la fois**, un par port.
- La page et l'icône montrent les écrans reliés.

## Non-objectifs

- Firmwares, `displays/common/`, simulateur (S20 et suivantes).
- Comparaison avec une version de firmware attendue (pas encore de firmware : le firmware annoncé est seulement montré).
- Wi-Fi / BLE (F49).
- Commande de flashage qui libère le port toute seule (le bouton « Libérer » suffit pour l'instant).

## Anti-objectifs

- Écrire quoi que ce soit sur un port avant un `hello` valide, ou ouvrir un port exclu (d'autres cartes ESP32 peuvent être branchées).
- Redémarrer une carte en ouvrant son port (DTR / RTS doivent rester bas).
- Une autorisation implicite : liaison perdue, écran figé, message illisible ne décident jamais rien.
- Bloquer le serveur, la page ou les autres écrans à cause d'une carte figée.

## Approches

| | Approche | Retenue |
| --- | --- | --- |
| A | Capacités par modèle (S11) : le serveur coupe selon des profils figés | non : chaque nouvel écran demande du code serveur, et le serveur coupe les textes sans connaître la police |
| B | Tout envoyer, l'écran prend ce qu'il peut, taille maximale respectée | base retenue |
| C | B + fiche par écran (rubriques cochées, nom), créée au premier `hello` | **oui** (choix de l'auteur) |

## Conception

### Protocole revu

**`hello`** (afficheur → serveur) :

| Champ | Type | Sens |
| --- | --- | --- |
| `protocol` | entier | `1` ; autre : `error` |
| `id` | texte, 1 à 64 caractères `[A-Za-z0-9._-]` | identifiant unique de l'unité (ex. `rond-3c84a1f0` tiré de l'adresse MAC de l'ESP32) ; clé de la fiche |
| `model` | texte | `round-s3`, `crowpanel-p4`, ou tout autre nom |
| `firmware` | texte | montré dans la page |
| `can_reply` | booléen | boutons Autoriser / Refuser |
| `sounds` | booléen | l'écran sonne (`sound` renseigné) |
| `sections` | liste de textes | rubriques que le firmware **sait** afficher, parmi le catalogue ; une inconnue est ignorée |
| `max_bytes` | entier | taille maximale d'un message du serveur que l'écran accepte, saut de ligne compris ; ramenée entre 4 096 et 262 144 ; absente : 16 384 |

Les anciens champs `capabilities.*` (dont `max_sessions`, `max_requests`, `max_notifications`, `charset`) disparaissent. Un `hello` invalide (champ obligatoire absent ou faux, `id` mal formé) est ignoré comme tout message invalide.

**Catalogue des rubriques** (côté serveur ; en ajouter une est du code serveur, ajouter un écran n'en demande pas) :

| Rubrique | Contenu de l'instantané |
| --- | --- |
| `quotas` | `quotas` |
| `agents` | `agents` (pastilles) |
| `notifications` | `notifications`, `notifications_more`, `more`, et `sound` |
| `requests` | `requests`, `requests_more` |
| `sessions` | `sessions`, `sessions_more`, sans détails : `id`, `tool`, `label`, `provider`, `state`, `state_label`, `autonomous`, `duration`, `duration_s` |
| `session_details` | ajoute aux sessions `project`, `title`, `name`, `model`, `branch`, `context` ; et aux demandes et notifications `session`, `project` (sinon vides). **Interrupteur du serveur seulement** : le firmware ne l'annonce pas ; proposé dès que l'écran annonce `sessions`, `requests` ou `notifications` ; **coché par défaut** (comme `v1.4.0`, où le rond montrait le projet) ; on le décoche pour un écran visible par d'autres |

Une rubrique envoyée = cochée dans la fiche **et** annoncée dans `sections`. `seq`, `server`, `paused`, `message` sont toujours envoyés. Une rubrique non envoyée garde ses listes vides (`[]`) et ses compteurs à 0 : la règle « jamais `null` » tient.

**Textes** : UTF-8 complet ; les bornes actuelles de `Fit` (commande 400, description 200…) restent comme garde-fou de taille, mais plus de repli Latin-1 côté serveur (le firmware du rond remplace ce que sa police n'a pas).

**Réduction à `max_bytes`** : si l'instantané dépasse, retirer dans cet ordre, un élément à la fois, en le comptant dans `…_more` : sessions au repos (la plus ancienne d'abord), sessions actives (la plus ancienne d'abord), demandes (la plus ancienne d'abord), notifications (la moins prioritaire d'abord) ; les quotas, les agents et la première notification restent toujours. Si cela ne suffit pas encore (cas pathologique), raccourcir les textes longs (commande, description) ; l'instantané envoyé ne dépasse **jamais** `max_bytes`.

Le reste du protocole ne change pas (messages `decision`, `dismiss`, `ping`, `result`, `error`, battement 10 s, perte 30 s, `seq`, `sound` jamais au premier instantané). Le README est réécrit en conséquence, avec ses exemples (vérifiés par les tests, instantanés construits par le serveur, `-update`).

### Fiches — `afficheurs.json`

Dans le dossier de configuration (`paths.ConfigDir`, à côté de `config.json` ; sous `<home>/config` avec `AGENT_BEACON_HOME`). Géré par le serveur, écrit d'un coup (temporaire puis renommage, mode et lien symbolique gardés comme `config.Save`), relu au démarrage puis **toutes les 10 s** (avec le relevé des ports) : une modification à la main valide est **adoptée** (une exclusion ajoutée à la main vaut dans les 10 s). Le serveur écrit en relisant d'abord le fichier sous son verrou (empreinte vérifiée : une action de la page sur une version périmée répond 409, rien n'est écrasé). Choix du constructeur.

```json
{
  "ecrans": {
    "rond-3c84a1f0": {
      "nom": "Rond du bureau",
      "modele": "round-s3",
      "rubriques": { "quotas": true, "agents": true, "notifications": true },
      "firmware": "2.0.0",
      "vu": "2026-12-09T15:40:00+01:00"
    }
  },
  "ports_exclus": ["/dev/cu.usbmodem2101"],
  "usb_en_plus": ["10C4:EA60"]
}
```

- **Premier `hello` d'un `id` inconnu** : fiche créée avec `nom` = `modele` suivi des 4 derniers caractères de l'`id`, et toutes les rubriques annoncées cochées, plus `session_details` quand il est proposé (valeur par défaut : tout ce qu'il sait afficher) ; la page la signale « Nouvel écran ».
- `modele`, `firmware`, `vu` sont mis à jour à chaque `hello` ; `nom` et `rubriques` seulement depuis la page.
- **Oublier** : fiche supprimée ; recréée au prochain `hello`.
- `ports_exclus` : chemins de port jamais ouverts (bouton « Ne jamais ouvrir » sur un port de la page, « Autoriser » pour le retirer).
- `usb_en_plus` : VID:PID ouverts en plus des deux connus (`303A:1001` rond, `1A86:7522` CrowPanel) ; ajouté depuis la page à partir d'un port vu (« Essayer ce port »).
- Fichier absent : aucune fiche, aucune exclusion. Fichier invalide (au démarrage ou plus tard ; vide ou blanc compris, ainsi qu'un nom de plus de 64 caractères ou avec un caractère de contrôle) : une ligne de journal, **aucun port ouvert et les liaisons en cours fermées** tant qu'il n'est pas corrigé (un fichier cassé ne doit pas lever des exclusions), les actions de la page refusées (« afficheurs.json est à corriger ») pour ne jamais écraser le fichier de l'utilisateur ; corrigé, tout reprend dans les 10 s.

### Liaison USB

- **Clé `displays.enabled`** dans `config.json` (`true`, à chaud) : faux = aucun port ouvert, liaisons fermées.
- **Détection** : `usb.Watcher` existant (toutes les 10 s, sans ouvrir de port). Un port est **candidat** si son VID:PID est connu ou dans `usb_en_plus`, que son chemin n'est pas dans `ports_exclus`, et que ce n'est pas un `/dev/tty.*` (seulement `/dev/cu.*`).
- **Ouverture** : mode brut, 115 200 bauds (sans effet sur l'USB natif, utile au pont CH340), **DTR et RTS tenus bas dès l'ouverture** (sinon la carte redémarre ou passe en téléchargement) ; un port sans lignes de contrôle (pty de test) est ouvert sans. Écritures et fermeture avec délai (sous macOS, fermer un port dont la carte ne lit plus peut bloquer : vider la file, fermer dans une goroutine, abandonner après 2 s). Limite connue : sous macOS, `open()` lève brièvement DTR et RTS avant qu'on puisse les baisser ; on les baisse aussitôt et on retire `HUPCL` pour que la fermeture ne les relève pas (même comportement que `v1.4.0`, vérifié sur l'USB natif du rond). La réaction du pont CH340 du CrowPanel sera vérifiée sur la carte en S23 ; S19 se termine sans carte, comme prévu par la feuille de route.
- **Poignée de main** : le serveur **lit seulement** jusqu'à un `hello` valide (le firmware le répète toutes les 2 s tant que le serveur ne s'est pas manifesté, et de nouveau dès 12 s sans message du serveur : un serveur redémarré ou un port rouvert ne lit qu'un `hello`). Lignes non JSON (journal de démarrage de la carte) ignorées. Pas de `hello` en 45 s : port fermé, marqué « aucun afficheur (pas de hello) », **pas rouvert** tant qu'il n'est pas débranché puis rebranché ou que l'utilisateur ne clique « Réessayer » (une carte de dev branchée n'est pas sollicitée en boucle). `protocol` différent : `error` envoyé, port fermé, même règle.
- **Qui peut décider** (choix du constructeur, par prudence) : une `decision` n'est acceptée que si l'écran a annoncé `can_reply`, que la rubrique `requests` lui est envoyée, et que la demande figurait dans le **dernier instantané envoyé à cet écran** avec cette réponse dans `answers` ; sinon `result` refusé (« Cet écran ne peut pas répondre à cette demande »), rien n'est décidé. Un `dismiss` n'est accepté que pour une notification du dernier instantané envoyé.
- **Liaison** : un `protocol.Stream` par liaison, rubriques tirées de la fiche ; instantané à chaque changement du cœur et toutes les 10 s ; `decision` → `core` (première décision gagne, pause respectée ; origine « afficheur <nom> » dans le journal), `result` renvoyé ; `dismiss` → `core.Dismiss`, `result`. Message de plus de 1 Kio ou invalide : ignoré.
- **Fin** : rien de valide reçu pendant 30 s, écriture qui ne passe pas en 2 s plus le temps de la ligne à 115 200 bauds (10 bits par octet : 64 Kio prennent près de 6 s au travers du CH340 ; carte figée), lecture en erreur (débranchée) : liaison fermée, journalisée ; port rouvert à sa prochaine détection s'il est encore là (carte figée : nouvel essai après 30 s).
- **Libérer** (bouton par écran relié) : liaison fermée, port non rouvert jusqu'à « Reprendre » ou rebranchement — pour flasher sans arrêter le serveur.
- **Plusieurs écrans à la fois** : une liaison par port, indépendantes ; deux ports qui annoncent le même `id` : le second est refusé (`error` « identifiant déjà relié »), fermé.

### Page, icône, API

- **Onglet Afficheurs** : une carte par fiche (reliée ou non) — nom (modifiable), modèle, `id`, firmware, état (« relié par /dev/cu.… depuis 10:42 », « vu le 9 déc. 15:40 », « Nouvel écran »), cases des rubriques (grisées si l'écran ne les annonce pas), taille du dernier instantané / maximum et ce qui a été retiré, boutons Libérer / Reprendre, Oublier ; puis les ports USB vus (existant) avec leur sort (candidat, exclu, aucun hello, inconnu) et les boutons Ne jamais ouvrir / Autoriser / Essayer ce port / Réessayer ; puis l'aperçu de l'instantané qu'un écran recevrait (remplace l'aperçu par modèle : par fiche, ou pour une fiche fictive « tout coché, 16 Kio »). Actions par `POST /action/afficheur` (jeton de la page, origine vérifiée, comme les autres).
- **Statut** : ligne « Afficheurs : 1 relié (Rond du bureau) », raison quand aucun ; **icône** : ligne « Afficheur : Rond du bureau relié » / « aucun afficheur » (reste de S17) ; `/api/etat` : `displays` `[{"id","name","model","state","port"}]`.
- `GET /api/instantane?modele=` devient `?ecran=<id>` (ou sans paramètre : fiche fictive tout coché).

## Tests (fin de session : « poignée de main, débranchement, carte figée, libération, port exclu jamais ouvert »)

- Protocole : décodage du nouveau `hello` (valide, `id` mal formé, `max_bytes` ramené, rubrique inconnue ignorée) ; rubriques filtrées (non cochée → liste vide, `session_details` absent → champs vides) ; réduction à `max_bytes` dans l'ordre de priorité, jamais dépassée, quotas et première notification gardés ; exemples réécrits et cités dans le README.
- Fiches : création au premier `hello` avec les défauts, mise à jour de `modele`/`firmware`/`vu`, nom et rubriques depuis la page, oubli, fichier invalide → aucun port ouvert, modification à la main détectée, écriture atomique.
- Liaison (paires `net.Pipe` et pty de `internal/pty`, ouvreur factice qui compte ses appels) : **rien écrit avant `hello`** ; journal de démarrage ignoré ; `hello` → instantané `seq` 1 sans son ; protocole différent → `error` puis fermeture ; décision → `core` → `result` → instantané sans la demande ; `dismiss` ; pause → `result` refusé ; 30 s sans message → fermée ; écriture bloquée → fermée en 2 s plus le temps de la ligne, sans bloquer les autres liaisons ; débranchement ; Libérer → pas rouvert, Reprendre → rouvert ; **port exclu jamais ouvert** (ouvreur jamais appelé) ; pas de `hello` en 45 s → pas rouvert avant rebranchement ou Réessayer ; deux écrans à la fois ; même `id` deux fois → second refusé ; `displays.enabled` faux → aucun port ouvert, liaisons fermées à chaud.
- Port réel : ouverture DTR/RTS bas testée sur un pty (sans lignes) ; l'essai sur carte attend les firmwares.
- Page : cartes, actions (sécurité habituelle), Statut, `/api/etat`, icône.

## Doc

`protocol/README.md` (réécrit), `docs/serveur.md` (paquet de la liaison, `afficheurs.json`), `docs/configuration.md` (`displays.enabled`, renvoi vers `afficheurs.json`), `docs/interface.md` (onglet Afficheurs, Statut, icône, avec capture), `docs/architecture.md` si elle décrit les capacités, `CLAUDE.md`, `ROADMAP.md` (étape 4 : transport et échange cochés).

## Laissé au constructeur

Nom et découpage du paquet de liaison (`internal/link` proposé) et du port série (`internal/serial`, appels système `termios` / `ioctl` du paquet `syscall`, sans dépendance ni cgo — `internal/pty` montre la manière), forme exacte des textes de la page, disposition des cartes.
