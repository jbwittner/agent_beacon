— « Mesure dans … » si le dernier battement annonce `next_in_s` |# Protocole série — version 4

Contrat entre l'ordinateur hôte et le Beacon. Il est partagé par le lot 1
([#12](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/12), réception
et affichage) et le lot 2 ([#13](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/13),
émission côté hôte), puis étendu par le lot 3 ([#14](https://forgejo.wittner.tech/jbwittner/agent_beacon/issues/14),
quotas réels). Toute évolution se fait ici d'abord, puis dans le code
des deux côtés et leurs tests : Beacon (`firmware/src/core/protocol.cpp`,
`test/test_protocol`) et hôte (`host/internal/protocol`, voir
[hote.md](hote.md)).

## Transport

| | |
|---|---|
| Liaison | USB CDC (port série virtuel), 115 200 bauds |
| Trame | une ligne = un objet JSON, terminée par `\n` (`\r\n` accepté) |
| Taille | 511 octets maximum par ligne, sans le retour à la ligne ; une ligne plus longue est ignorée en entier |
| Encodage | UTF-8 |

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
| `provider` | chaîne | oui | fournisseur ; seule valeur acceptée : `"claude"` |
| `test` | booléen | non (`false`) | `true` pour toute donnée de fixture : l'écran affiche « données de test » |
| `status` | chaîne | non (absent) | l'hôte **ne peut pas lire** les quotas : l'écran affiche un état dédié à la place des quotas (voir plus bas) |
| `age_s` | nombre ≥ 0 | non (inconnu) | **âge de la mesure** au moment de l'émission. Au-delà de 20 min, le Beacon grise les valeurs et affiche leur âge |
| `next_in_s` | nombre ≥ 0 | non (inconnu) | secondes avant la **prochaine mesure** prévue par l'hôte, au moment de l'émission : minuteur en bas d'écran. `0` : mesure en cours |
| `five_hour` | objet ou `null` | non | fenêtre glissante de 5 heures |
| `seven_day` | objet ou `null` | non | fenêtre de 7 jours (« hebdomadaire ») |
| `….used` | nombre ≥ 0 | non | **part utilisée** du quota : `0.62` = 62 % utilisés. Peut dépasser `1.0` |
| `….reset_in_s` | nombre ≥ 0 | non | secondes restantes avant le reset de la fenêtre, **calculées au moment de l'émission** |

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
   valeur à chaque émission. Renvoyer un ancien message tel quel ferait passer
   une ancienne mesure pour fraîche (#13).
4. **Reset dépassé.** Quand le compte à rebours atteint zéro sans nouveau
   message, la fenêtre est grisée (« reset atteint ») : la valeur reçue
   décrit une période terminée.
5. `reset_in_s` sans `used` est ignoré. Au-delà de 30 jours, il est rejeté
   comme invalide.
. **Âge et minuteur sont relatifs**, comme `reset_in_s` : le Beacon les fait
   avancer à partir de la réception. Absents, il n'affiche ni âge ni minuteur ;
   invalides (négatifs, mauvais type, au-delà de 30 jours), ils sont ignorés et
   signalés. Une mesure ancienne garde sa valeur, grisée et sans couleur de
   seuil, jusqu'au reset de sa fenêtre.

### Quotas illisibles : `status`

Quand l'hôte ne peut pas lire les quotas tant que l'utilisateur n'a pas agi
(#14), il envoie un message `quota` avec `status` et les deux fenêtres à
`null` :

```json
{"quota":{"provider":"claude","test":false,"status":"token_expired","five_hour":null,"seven_day":null}}
```

| `status` | Cause côté PC | Écran |
|---|---|---|
| `token_expired` | jeton de Claude Code expiré ; Claude Code le renouvellera à sa prochaine utilisation | « En veille — Ouvre Claude Code » |
| `auth_refused` | Anthropic refuse le jeton, même relu | « Accès Claude refusé — Reconnecte Claude Code » |
| `no_credentials` | identifiants de Claude Code absents ou illisibles | « Claude Code introuvable — Connecte-toi à Claude Code » |
| autre valeur | motif ajouté par un hôte plus récent | « Quotas indisponibles — Voir beacon-host sur le PC » |

Comme tout message `quota`, il remplace l'instantané : les anciennes valeurs
ne reviennent pas. Le prochain `quota` sans `status` réaffiche les quotas.
Un `status` qui n'est pas une chaîne compte comme « autre valeur ».

Une erreur passagère (réseau, serveur, limite de requêtes) n'est **pas** un
`status` : l'hôte continue d'envoyer la dernière mesure avec son âge
(`age_s`), et le Beacon la grise quand elle vieillit (voir [hote.md](hote.md),
« Ce qui est émis »).

Un firmware en version 2 ignore `status` : il grise les deux fenêtres
(« donnée absente »), sans rien inventer.

### Battement : `{}`

Tout objet JSON valide, même vide, prouve que la liaison est vivante. L'hôte
envoie un message au moins toutes les **10 secondes** ; `{}` suffit quand il
n'a rien de nouveau. Le Beacon tolère ainsi deux battements manqués avant de
se déclarer déconnecté (30 s).

Un hôte qui n'a **encore aucune mesure** mais en a prévu une (premier
lancement, requêtes limitées par Anthropic) l'annonce dans son battement :

```json
{"next_in_s":840}
```

`next_in_s` à la racine a le même sens et les mêmes limites que dans `quota`
(secondes avant la mesure, `0` : en cours, invalide → ignoré et signalé). Tant
qu'aucun `quota` n'est reçu, l'écran affiche « En attente de données —
Mesure dans 14 min ». Chaque battement remplace le précédent : `{}` efface
l'échéance. Dans un message qui contient `quota`, il est ignoré (le `quota`
porte le sien). Un firmware plus ancien l'ignore : « En attente de données »
seul, sans rien inventer — le protocole reste en version 4.

## Beacon → hôte

Le Beacon n'envoie que des logs : des lignes qui commencent par `#`, que
l'hôte peut afficher pour la mise au point mais ne doit pas interpréter.

| Log | Cause |
|---|---|
| `# pret (protocole 4, firmware 46783bf4)` | démarrage terminé ; l'empreinte identifie le firmware flashé (`./dev.sh version`) |
| `# ok` | message compris entièrement |
| `# partiellement ignore : …` | message valide dont une partie a été ignorée (le détail suit) |
| `# ligne ignoree : …` | JSON illisible ou qui n'est pas un objet |
| `# ligne trop longue, ignoree` | plus de 511 octets |
| `# liaison perdue : quotas effaces` | aucun message depuis 30 s |

## Liaison

| État | Condition | Écran |
|---|---|---|
| Déconnecté | rien reçu depuis le démarrage, ou depuis **30 s** | « Déconnecté — Aucune information reçue » |
| En attente de données | messages reçus, mais aucun `quota` depuis la (re)connexion | « En attente de données » |
| Actif | au moins un `quota` reçu depuis la (re)connexion | quotas |
| Quotas illisibles | dernier `quota` reçu avec un `status` | état dédié (voir `status`) |

À la perte de liaison, le Beacon **oublie** les quotas. Rien n'est restauré à
la reprise : il faut un nouveau message `quota` (#11).

## Migration depuis la version 3

Ajout des champs facultatifs `age_s` et `next_in_s` dans `quota`. L'hôte
n'envoie plus les fenêtres à `null` au bout de 5 min sans mesure : il garde
la dernière valeur avec son âge (24 h au plus), et le Beacon la grise. Un
firmware v3 ignore les deux champs : il affiche la valeur comme actuelle.

## Migration depuis la version 2

Ajout du champ facultatif `status` dans `quota` (#14). Rien d'autre ne change :
un hôte v2 reste compris tel quel.

## Migration depuis la version 1

| Version 1 | Version 2 |
|---|---|
| `{"q5h":0.62}` | `{"quota":{"provider":"claude","five_hour":{"used":0.62}}}` |
| `{"qweek":0.35}` | `"seven_day":{"used":0.35}` dans le même `quota` |
| `{"reset":"14:30"}` (heure locale, 5 h seulement) | `"reset_in_s"` dans chaque fenêtre |
| champs appliqués un par un | instantané complet par fournisseur |
| `alert`, `clear`, réponse `{"t":"ack"}` | retirés pour l'instant (ignorés s'ils sont envoyés) |

Le Beacon logue `# partiellement ignore : ancien format q5h/qweek/reset ignore, …`
quand il reçoit les anciennes clés de quotas.

## Essayer

L'hôte de référence est `beacon-host` ([hote.md](hote.md)) :

```bash
./dev.sh host                      # vers la carte ; quotas réels de Claude
./dev.sh host -test-api            # vers la carte ; quotas d'essai par l'API de test (Bruno, curl)
./dev.sh host -test-api -port -    # lignes affichées sur la sortie standard
```

### Sans hôte

Le simulateur accepte exactement ces lignes sur son entrée standard :

```bash
./dev.sh sim
{"quota":{"provider":"claude","test":true,"five_hour":{"used":0.4,"reset_in_s":3600}}}
```
