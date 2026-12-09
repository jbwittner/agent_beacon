# Architecture

Agent Beacon, ce sont deux choses séparées : un **serveur local** (`agent-beacon`, Go) qui sait tout et décide de tout, et des **afficheurs** qui ne font que de la mise en page (l'écran rond, le CrowPanel, la page de suivi, l'icône de barre des menus). La conception complète est dans [`docs/superpowers/specs/2026-12-07-refonte-agent-beacon-design.md`](superpowers/specs/2026-12-07-refonte-agent-beacon-design.md) ; l'avancement dans [`ROADMAP.md`](../ROADMAP.md).

## Vue d'ensemble

```mermaid
flowchart LR
    subgraph Outils["Outils d'agent (sur le Mac)"]
        CC["Claude Code<br/>CLI · Desktop · claude -p"]
        OC["opencode<br/>service local (CLI, Desktop)"]
    end
    subgraph Serveur["agent-beacon"]
        SC["source claude-code<br/>beacon-hook → POST /hook/claude<br/>transcripts, sessions/&lt;pid&gt;.json"]
        SO["source opencode<br/>SSE /api/event + REST"]
        CORE["cœur<br/>sessions · demandes · décisions<br/>file de notifications · pause"]
        DISP["règles d'affichage<br/>(paquet display)"]
        PROTO["protocole<br/>(paquet protocol)"]
        LINK["liaisons USB<br/>(paquets link, displays, serial)<br/>fiches afficheurs.json"]
        WEB["page de suivi<br/>127.0.0.1:7342"]
    end
    subgraph Afficheurs
        R["écran rond"]
        P["CrowPanel 10.1&quot;"]
        NAV["navigateur"]
        M["beacon-menubar"]
    end
    CC -- hooks --> SC
    SC -- décision --> CC
    OC <-- "SSE, REST" --> SO
    SC <--> CORE
    SO <--> CORE
    CORE --> DISP --> PROTO
    DISP --> WEB
    LINK -- "instantanés (USB série)" --> R & P
    R & P -- "hello, decision, dismiss" --> LINK
    PROTO --> LINK
    LINK <--> CORE
    WEB <--> NAV
    WEB -- "/api/events" --> M
```

## Rôle de chaque partie

| Partie | Rôle | Ne fait jamais |
| --- | --- | --- |
| **Sources** (`internal/sources/…`) | Traduisent un outil en notions communes : sessions, demandes, santé ; exécutent une décision qu'on leur confie | Décider, garder une file, connaître un afficheur |
| **Cœur** (`internal/core`) | Tient sessions et demandes, la file de notifications, la pause ; route une décision vers sa source (la première gagne), retire une demande à son délai | Connaître un outil ou un écran ; autoriser sans `Decision` explicite |
| **Règles d'affichage** (`internal/display`) | Conclusions : niveaux de quota, textes français, durées, « +N », compteur d'agents, libellés | Lire autre chose que ce qu'on lui passe (paquet pur, heure comprise) |
| **Protocole** (`internal/protocol`) | Messages serveur ↔ afficheurs, lecture tolérante, instantané limité aux rubriques de la fiche d'un écran et à la taille qu'il accepte ([spécification](../protocol/README.md)) | Ouvrir un port (c'est la liaison) |
| **Liaison USB** (`internal/link`, `internal/displays`, `internal/serial`) | Ouvre les ports candidats (DTR et RTS bas), attend un `hello` valide avant d'écrire, envoie les instantanés selon la fiche de chaque écran (`afficheurs.json`), contrôle ses gestes sur le dernier instantané envoyé, ferme une carte figée sans bloquer les autres | Ouvrir un port exclu ou inconnu ; écrire avant un `hello` ; décider à la place de l'écran |
| **Page de suivi** (`internal/web`) | Mêmes conclusions en HTML (htmx, SSE), JSON pour les clients locaux, routes à jeton | Recopier une règle d'affichage dans le navigateur |
| **Afficheurs** (`displays/…`, à venir) | Mise en page, sons, gestes (`decision`, `dismiss`) | Calculer un niveau, trier, garder un historique |

## Flux d'une permission, de bout en bout

```mermaid
sequenceDiagram
    participant Agent as Claude Code / opencode
    participant Src as source
    participant Core as cœur
    participant Aff as afficheur ou page
    Agent->>Src: permission demandée (hook bloquant, ou permission.asked)
    Src->>Core: Sink.Request
    Core-->>Aff: instantané (demande + notification « Autorisation demandée »)
    alt réponse depuis un afficheur ou la page
        Aff->>Core: Decide(allow_once | deny)
        Core->>Src: Source.Decide
        Src->>Agent: réponse (JSON du hook, ou POST …/reply once|reject)
        Core-->>Aff: instantané (demande retirée)
    else réponse dans l'outil
        Agent->>Src: suite de la session (PostToolUse, permission.replied…)
        Src->>Core: Sink.RequestClosed
    else délai dépassé
        Core->>Src: Source.Release (sans décision)
        Note over Agent: le dialogue normal de l'outil reste seul juge
    end
```

Aucun chemin ne produit d'autorisation sans une décision `allow_once` explicite : délai, pause, liaison perdue, source relancée, serveur arrêté ne valent jamais autorisation.

## Règles de dépendance entre paquets

```mermaid
flowchart TD
    main["cmd/agent-beacon"] --> web & sources & core & config & paths & access & lien & autres["logfile, single, presence, usb, menubar, ressources"]
    hook["cmd/beacon-hook"] --> access & paths & claude
    web["internal/web"] --> protocol & display & core & access & lien & fiches
    lien["internal/link"] --> protocol & fiches & serial["internal/serial"] & usb["internal/usb"] & core
    fiches["internal/displays"] --> protocol
    protocol["internal/protocol"] --> display & core
    display["internal/display"] --> core
    sources["internal/sources/claude, opencode, demo, fake"] --> core
    claude["internal/sources/claude"] --> core
    core["internal/core"]
```

- `core` ne dépend d'aucun paquet du serveur. Les sources ne dépendent que de `core` : aucune ne connaît `display`, `protocol` ni `web`.
- `display` est pur (aucune entrée-sortie) ; `protocol` ne fait que construire et lire des messages.
- Seul `cmd/agent-beacon` assemble : configuration, sources, cœur, liaisons USB, page.
- Le serveur reste **sans cgo et sans dépendance externe** ; l'icône (`menubar/`, cgo) est un module et un binaire à part.

## Recettes

### Ajouter une source (un nouvel outil d'agent)

1. Un paquet `internal/sources/<outil>` qui implémente `core.Source` : `Name` (minuscules, tirets), `Capabilities` (`ReplyPermission` s'il sait exécuter une décision), `Run` (republie tout ce qu'il suit à chaque lancement, signale sa santé, réessaie si l'outil est absent), `Decide`, `Release` (rend la main sans décision, vite).
2. Traduire l'outil en `core.Session` (état complet à chaque changement, `Tool` pour le logo, `Origin`, `Provider` pour le compteur d'agents) et en `core.Request` (permission ou question). Une demande répondue dans l'outil est retirée par `Sink.RequestClosed`.
3. Des tests contre un faux service (`httptest`) ou des captures réelles, tolérants aux champs inconnus.
4. L'ajouter dans `cmd/agent-beacon` (`main.go`), avec sa clé de configuration s'il en faut une, sa ligne de vérification au démarrage (`internal/presence`).
5. Le documenter dans `docs/sources.md` (ce qui est lu, ce qui ne sort jamais de la machine, limites connues), et son libellé dans `display.ToolName`.

Rien d'autre ne change : le cœur, les règles d'affichage, le protocole et les écrans ne font aucun cas particulier selon l'outil.

### Ajouter un afficheur

1. Lire [`protocol/README.md`](../protocol/README.md) : `hello` avec son identifiant unique, les rubriques qu'il sait afficher et la taille maximale qu'il accepte, puis dessiner chaque `snapshot` tel quel ; renvoyer `decision` (si l'écran a des boutons), `dismiss`, `ping`.
2. Un écran ESP-IDF reprend [`displays/common/`](../displays/common/) (lecture du protocole, liaison, gestes permis, comptes à rebours ; testé sur les exemples de `protocol/examples/`) et n'écrit que ses pilotes et sa mise en page ; un autre langage rejoue ces exemples dans ses tests. Les textes et niveaux sont déjà calculés. Le [simulateur console](afficheurs/commun.md#simulateur-console) et les [scénarios](afficheurs/commun.md#scénarios) servent d'écran et de serveur de référence.
3. Rien à ajouter côté serveur : sa fiche est créée à son premier `hello` (rubriques cochées par défaut : tout ce qu'il annonce). Une rubrique nouvelle, elle, est du code serveur (`protocol.Catalog`).
4. Sa page `docs/afficheurs/<écran>.md` : matériel, compilation, flashage, chaque état avec captures du simulateur.
