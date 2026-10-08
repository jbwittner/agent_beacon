# Programme du PC : beacon-host

`beacon-host` est le programme qui tourne sur l'ordinateur et alimente le
Beacon par USB. Il implémente le lot 2 de
[#4](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/4)
([#13](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/13)) :
**acheminer vers le Beacon les quotas connus du PC**, sans altération, en
gardant distinctes les données absentes, sans faire passer une ancienne mesure
pour fraîche, et en distinguant les essais du parcours réel.

La récupération des quotas Claude n'en fait pas partie : c'est le lot 3
([#14](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/14)). En
attendant, des quotas **d'essai** peuvent être injectés par une **API de
test** locale, fermée par défaut.

```
                       ┌──────────────── beacon-host ────────────────┐
 Bruno, curl ──PUT───▶ │ API de test ─▶ instantané ─▶ protocole v2 ─▶│──USB──▶ Beacon
 (-test-api seulement) │ (127.0.0.1)    heures        recalculé,     │
                       │                absolues      toutes les 10 s│
 récupération Claude ─▶│  (#14, à venir)                             │
                       └─────────────────────────────────────────────┘
```

## Lancer

Prérequis : Go 1.27 ou plus (voir le [README](../README.md#prérequis)).

```bash
./dev.sh host                 # battements seuls : le Beacon reste « En attente de données »
./dev.sh host -test-api       # + API de test sur http://127.0.0.1:7341
```

`./dev.sh host` compile le programme (dans `.pio/host/beacon-host`) puis le
lance au premier plan, jusqu'à **Ctrl-C**. Il n'est pas installé comme
service : pour le garder en fond, le lancer dans un terminal à part.

Le Beacon peut être branché avant ou après : le programme l'attend, puis
reprend seul après un débranchement.

Sans `-test-api`, `beacon-host` n'a pas encore de source de quotas (#14) : il
tient la liaison par des battements, et le Beacon affiche « En attente de
données ».

### Options

| Option | Défaut | Sens |
|---|---|---|
| `-test-api` | fermée | ouvre l'API de test |
| `-test-api-addr <hôte:port>` | `127.0.0.1:7341` | adresse de l'API ; boucle locale obligatoire |
| `-port <chemin>` | détecté | port série du Beacon ; `-` = sortie standard (voir plus bas) |
| `-max-age <durée>` | `5m` | au-delà, la mesure est envoyée comme absente |
| `-heartbeat <durée>` | `10s` | intervalle maximal entre deux émissions ; doit rester sous 30 s |
| `-v` | | journalise chaque ligne envoyée et chaque `# ok` reçu |

Le port est détecté par son identifiant USB : le premier port Espressif
(VID `303A`, celui de l'USB intégré de l'ESP32-S3). Si plusieurs cartes sont
branchées, la première est prise et les autres sont signalées ; `-port` permet
de choisir.

**Un port série n'a qu'un seul utilisateur.** Tant que `beacon-host` tourne,
`./dev.sh upload`, `monitor` et `send` ne peuvent pas ouvrir le port : arrêter
`beacon-host` d'abord (Ctrl-C), le relancer ensuite.

## API de test

Ouverte seulement avec `-test-api`. Elle sert à essayer le Beacon et la
liaison avec des quotas choisis, avant que la récupération réelle (#14)
existe.

| Requête | Effet |
|---|---|
| `PUT /v1/quota` | dépose un instantané d'essai ; il part vers le Beacon dans la seconde |
| `GET /v1/status` | état de la liaison et de l'instantané courant |

```bash
curl -X PUT http://127.0.0.1:7341/v1/quota \
  --data '{"provider":"claude","five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":{"used":0.35,"reset_in_s":302400}}'
```

**Tout ce qui passe par l'API part avec `test: true`** (bandeau « données de
test » sur le Beacon), quoi que dise la requête : un essai ne peut pas passer
pour le parcours réel.

### Sécurité

- **Fermée par défaut** : sans `-test-api`, aucun port n'est ouvert.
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

Le corps est un instantané complet des quotas Claude :

```json
{
  "provider": "claude",
  "acquired_at": "2026-10-08T14:00:00+02:00",
  "five_hour": {"used": 0.62, "resets_at": "2026-10-08T15:30:00+02:00"},
  "seven_day": {"used": 0.35, "reset_in_s": 302400}
}
```

| Champ | Type | Obligatoire | Sens |
|---|---|---|---|
| `provider` | chaîne | oui | seule valeur acceptée : `"claude"` |
| `acquired_at` | date RFC 3339 | non (réception) | **moment de la mesure** ; une date ancienne permet d'essayer la péremption |
| `five_hour`, `seven_day` | objet ou `null` | non | fenêtres 5 heures et 7 jours ; absente ou `null` = inconnue |
| `….used` | nombre ≥ 0 | oui dans une fenêtre | part utilisée : `0.62` = 62 %, peut dépasser 1 |
| `….resets_at` | date RFC 3339 | non | heure **absolue** du reset |
| `….reset_in_s` | nombre ≥ 0 | non | ou : secondes entre `acquired_at` et le reset |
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

- `line` : la ligne exacte qui part vers le Beacon (à cet instant) ;
- `state` : `fresh`, ou `stale` si `acquired_at` est déjà plus vieux que
  `-max-age` ;
- `warnings` : ce qui a été ignoré (voir plus bas).

Chaque `PUT` **remplace** l'instantané précédent. S'il en arrive plusieurs
dans la même seconde, seul le dernier part : c'est l'état courant qui compte.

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
    "board": "# pret (protocole 2, firmware 46783bf4)",
    "last_line": "{\"quota\":{…}}",
    "last_sent_at": "2026-10-08T14:00:10+02:00",
    "acks": 12,
    "last_log": "# partiellement ignore : …"
  },
  "quota": {
    "state": "fresh",
    "age_s": 10,
    "snapshot": {"provider": "claude", "test": true, "acquired_at": "…", "five_hour": {…}, "seven_day": null},
    "next_line": "{\"quota\":{…}}"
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
| `quota.state` | `none` (rien déposé : battements seuls), `fresh`, `stale` |
| `quota.snapshot` | instantané courant, heures absolues |
| `quota.next_line` | ligne qui partirait maintenant |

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

- Dans l'application Bruno : ouvrir le dossier `host/bruno`, choisir
  l'environnement `local`, lancer `beacon-host -test-api`, puis envoyer les
  requêtes une à une en regardant l'écran.
- En ligne de commande : `./dev.sh api-test` rejoue toute la collection
  (Bruno CLI récupéré par `npx`, Node.js requis), contre un `beacon-host`
  lancé avec `-test-api`.

## Ce qui est émis

Toutes les lignes suivent le [protocole v2](protocole.md).

| Situation | Ligne envoyée | Écran du Beacon |
|---|---|---|
| aucune mesure (pas de `-test-api`, ou rien déposé) | `{}` (battement) | « En attente de données » |
| mesure plus récente que `-max-age` | `{"quota":{…}}` avec les valeurs, `reset_in_s` recalculé | quotas |
| mesure plus vieille que `-max-age` | `{"quota":{"provider":"claude","test":…,"five_hour":null,"seven_day":null}}` | deux fenêtres grisées « donnée absente » |
| `beacon-host` arrêté | rien | « Déconnecté » au bout de 30 s |

Détails :

- **Une émission au moins toutes les 10 s**, toujours recalculée : le
  message `quota` sert aussi de battement. Le Beacon tolère deux émissions
  manquées (perte de liaison à 30 s).
- **Envoi immédiat** (dans la seconde) quand un instantané est déposé, quand
  la mesure devient périmée, et quand la carte annonce son démarrage
  (`# pret`).
- **Une fenêtre inconnue part à `null`**, jamais omise : un message `quota`
  est un instantané complet, et omettre une fenêtre connue l'effacerait.
- **`reset_in_s`** est arrondi vers le bas (le reset n'est jamais annoncé
  plus tard que prévu) ; un reset passé part à `0` (le Beacon grise la
  fenêtre, « reset atteint ») ; un reset à plus de 30 jours, que le Beacon
  rejetterait, part inconnu.
- **Les valeurs `used` ne sont pas transformées** : `0.62` reçu, `0.62` envoyé.

### Pourquoi une mesure périmée est envoyée « absente »

Le protocole v2 ne transporte pas l'âge d'une mesure, et le Beacon garde
affiché le dernier `quota` reçu tant que la liaison vit. Si la source se tait
(récupération en échec), continuer à émettre la dernière valeur la ferait
passer pour actuelle ; n'envoyer que des battements laisserait l'ancienne
valeur à l'écran. Envoyer les fenêtres à `null` est la seule façon, dans le
protocole actuel, de dire « je ne sais plus ». La limite par défaut (5 min)
laisse passer quelques échecs du rafraîchissement prévu chaque minute par #14.
Voir [decisions.md](decisions.md) (D16).

## Liaison avec la carte

1. **Ouverture.** DTR et RTS sont demandés bas (pas de mode téléchargement).
   Sur macOS, l'ouverture redémarre quand même la carte.
2. **Attente de `# pret`** (4 s au plus) : ce qui serait envoyé pendant le
   redémarrage serait perdu. Si la carte ne redémarre pas, elle ne l'annonce
   pas : l'émission commence après le délai.
3. **Émission** comme décrit plus haut.
4. **Coupure** (câble débranché, carte éteinte) : le port est refermé et
   rouvert toutes les 2 s, en détectant à nouveau la carte (son nom peut
   changer). Une même erreur n'est journalisée qu'une fois.

Le Beacon n'envoie que des logs (`# …`). `beacon-host` les affiche préfixés
par `<`, sauf `# ok` (affiché avec `-v`, compté dans `link.acks`) ; il ne les
interprète pas, sauf `# pret`, qui déclenche un renvoi, et dont la version de
protocole est vérifiée.

Les logs de `beacon-host` vont sur la sortie d'erreur, horodatés :

```
beacon-host 14:00:00 API de test ouverte : http://127.0.0.1:7341 (PUT /v1/quota, GET /v1/status)
beacon-host 14:00:00 source : API de test http://127.0.0.1:7341 ; mesure périmée après 5m0s ; émission toutes les 10s
beacon-host 14:00:00 liaison ouverte : /dev/cu.usbmodem1101
beacon-host 14:00:01 < # pret (protocole 2, firmware 46783bf4)
beacon-host 14:00:01 aucune mesure valide : battements seuls (Beacon « En attente de données »)
beacon-host 14:00:05 API de test : nouvel instantané, mesuré le 2026-10-08 14:00:05, données de test, 5 h used=0.62 reset 2026-10-08 15:30, 7 jours used=0.35 reset 2026-10-11 22:00
beacon-host 14:00:05 mesure à jour : quotas transmis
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
carte.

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
├── cmd/beacon-host/main.go     options, ouverture de l'API, choix du port, lancement
├── internal/quota/             instantané (heures absolues), lecture et validation du JSON d'essai
├── internal/protocol/          instantané → ligne du protocole v2 (péremption, reset_in_s)
├── internal/feed/              relie source et protocole ; journalise les changements une fois
├── internal/link/              liaison : attente de « # pret », émission, reprise, état (Monitor)
├── internal/api/               API de test : magasin de l'instantané, routes, contrôle du Host
├── internal/serialport/        détection (VID 303A) et ouverture du port
├── internal/scenario/          lecture des scénarios (scenarios/*.txt) pour beacon-send
├── internal/simport/           pont port virtuel ↔ simulateur passif
├── cmd/beacon-send/main.go     rejoue un scénario sur la carte (./dev.sh send)
├── cmd/sim-port/main.go        simulateur derrière un port virtuel (./dev.sh sim-port)
└── bruno/                      collection Bruno de l'API de test
```

Règles :

- **Le temps est un paramètre** (`now`) dans `quota`, `protocol`, `feed` et
  `api` : les tests fixent l'heure.
- **`link` ne connaît pas le contenu** des lignes : il les demande à un
  `Feed`. Il se teste avec une fausse carte (`net.Pipe`).
- **Une donnée absente n'est pas zéro** : pointeur `nil` pour une fenêtre
  inconnue, `ResetsAt` nul pour un reset inconnu.
- **L'API ne touche pas la liaison** : elle dépose dans un `api.Store`, que
  la liaison relit chaque seconde (deux goroutines, un mutex).

### Brancher la récupération réelle (#14)

`feed.Source` est l'interface d'une source de quotas :

```go
type Source interface {
	Refresh(now time.Time) (changed bool, warnings []string, err error)
	Current() *quota.Snapshot
}
```

#14 en ajoute une implémentation dans `host/internal/`, branchée dans
`main.go` à la place du magasin de l'API quand l'API de test est fermée, sans
toucher à `link` ni à `protocol`. Elle doit dater chaque mesure
(`AcquiredAt`) du moment de la récupération réussie, donner des heures de
reset absolues, et laisser `Test` à faux.

## Tests

```bash
./dev.sh host-test            # go vet + tests de tous les paquets
./dev.sh host-test -race -v   # options passées à go test
./dev.sh api-test             # collection Bruno, contre un beacon-host lancé avec -test-api
```

| Paquet | Vérifie |
|---|---|
| `quota` | lecture du JSON : valeurs intactes, toujours `test`, datation à la réception, fenêtre invalide → absente seule, rendu au format d'entrée |
| `protocol` | ligne identique à l'exemple de `protocole.md`, `null` pour l'inconnu, `0` mesuré ≠ absent, `reset_in_s` décroissant, péremption, reset passé/lointain, taille ≤ 511 octets |
| `feed` | envoi immédiat d'un nouvel instantané et du passage à « périmé », erreurs journalisées une fois |
| `link` | attente de `# pret`, émission sans `# pret` après délai, battement, renvoi au redémarrage de la carte, reprise après débranchement, sortie standard, état exposé |
| `api` | dépôt en donnée de test, ligne rendue, avertissements, refus (400, 405, 404, 413), état, refus d'un `Host` non local |
| `scenario` | lecture d'un scénario : messages, commentaires, `@wait`, `@shot`, `@touch`, `@quit`, arrêt sur Ctrl-C |
| `simport` | pont : hôte → simulateur, logs `#` seuls vers l'hôte, commandes de la console, fin du simulateur |

Parcours manuel de bout en bout : `./dev.sh sim-port`, `./dev.sh host
-test-api -port …`, puis la collection Bruno (voir plus haut), ou la vraie
carte.

## Vérifications de #13

| Vérification du ticket | Comment |
|---|---|
| Une entrée identifiée côté PC est reçue par le Beacon sans altération de valeur, de sens ou de fenêtre | `used` transmis tel quel, chaque fenêtre sous sa clé (tests `protocol`, requêtes Bruno) ; la réponse du `PUT` montre la ligne envoyée ; `link.acks` compte les `# ok` du Beacon |
| Les informations manquantes restent distinctes des valeurs mesurées | fenêtre inconnue ou invalide → `null`, reset inconnu → pas de `reset_in_s` ; un 0 mesuré part comme `0` |
| Une retransmission ne transforme pas une ancienne acquisition en donnée fraîche | heures absolues : `reset_in_s` recalculé à chaque émission ; au-delà de `-max-age`, fenêtres envoyées absentes |
| Les essais avec fixtures sont distingués du parcours réel | tout ce qui passe par l'API de test part avec `test: true` → bandeau « données de test » ; l'API est fermée par défaut |
