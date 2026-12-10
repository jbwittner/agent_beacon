# Mise en page des écrans (CrowPanel 10.1", rond) — conception

10 décembre 2026 · suite de S21 de la [feuille de route](../../../ROADMAP.md) · maquettes discutées en séance (HTML inline, non gardées)

## Intention

Le CrowPanel est l'écran de bureau. En levant les yeux, l'auteur veut voir **ses quotas**, **ses agents en cours**, **si des agents attendent**, et **tout de suite le fournisseur** (Claude, Copilot) de chacun. Il veut aussi une vue d'ensemble (tous les agents, les notifications) et, pour chaque outil, une page plus détaillée. Les mascottes animées de Claude et de Copilot de l'ancien rond (v1.4.0) reviennent : elles identifient le fournisseur d'un coup d'œil et rendent l'écran vivant.

Le simulateur SDL (fait, S21) dessine déjà une page provisoire ; cette conception la remplace.

## Objectifs, non-objectifs, anti-objectifs

**Objectifs**

- Trois pages : **Tout** (accueil), **Claude Code**, **opencode** — une page par **outil**, choix de l'auteur.
- Ce qui attend se voit toujours, quelle que soit la page.
- Fournisseur visible partout : couleur (pastille, mascotte) et texte (« via Copilot »).
- Les huit idées retenues par l'auteur (« je garde tout ») : compte à rebours, alerte pulsée, bandeau de pause, mascottes qui réagissent, économiseur, courbe 24 h, contexte en %, détail d'une carte.

**Non-objectifs (ici)**

- Répondre à une question, approuver un plan (F13, plus tard).
- Plusieurs écrans simultanés pour des pages différentes, réglages sur l'écran (tout se règle dans la page web).
- Les pilotes de la carte (S23).

**Anti-objectifs** (échec même si ça « marche »)

- Une règle recopiée dans le firmware : niveaux, regroupements, seuils, textes français sont calculés par le serveur (principe du [protocole](../../../protocol/README.md) : « le serveur décide, l'afficheur dessine »).
- L'écran qui change de page tout seul pendant qu'on le regarde (l'auteur n'était pas convaincu par la bascule automatique).
- Une autorisation implicite : rien n'est jamais autorisé sans un appui sur Autoriser.
- Des Autoriser / Refuser collés : ils restent **bien séparés** (F33).

## Contraintes

- Dalle 1024×600 RGB565, tactile GT911 (5 doigts), ESP32-P4, LVGL 9.5 ; même code de mise en page sur la carte et dans le simulateur (`displays/crowpanel-p4/ui/`, LVGL + `displays/common` seulement).
- Instantané ≤ 32 Kio (`max_bytes` du CrowPanel) ; le serveur réduit par priorité (sessions au repos d'abord).
- Textes français, polices générées avec accents (`./dev.sh fonts`), pas d'emoji dans les polices.
- Validation au simulateur, captures pour la doc (`./dev.sh captures crowpanel-p4`).

## Approches considérées (choisies en séance, sur maquettes)

| Approche | Pour | Contre | Retenue |
| --- | --- | --- | --- |
| A — une colonne par fournisseur | fournisseur évident | colonne vide si tout passe par Claude | non |
| B — bandeau de quotas + grille de cartes | simple, dense | fournisseur seulement par couleur | base des pages d'outil |
| C — ce qui attend à gauche, le reste à droite | priorité aux demandes | quotas tassés, pas de vue par outil | non |
| **Pages par outil + page Tout** | vue d'ensemble et détail, ce qui attend visible partout par les onglets | une page de plus à concevoir | **oui** |

Page par **outil** (Claude Code / opencode) plutôt que par abonnement (Claude / Copilot) : choix de l'auteur. Conséquence assumée : la page opencode montre les quotas des abonnements que ses sessions consomment (Copilot aujourd'hui ; Claude si opencode passe un jour par le compte Anthropic).

Bascule automatique vers la page qui attend : écartée (l'auteur n'était pas convaincu). Remplacée par l'alerte pulsée, les onglets qui comptent ce qui attend, et le retour à **Tout** après inactivité.

## Ce que l'auteur a décidé

### Structure

```
┌ [Tout ⧗2] [Claude Code ●2 ⧗1] [opencode ●1 ⧗1] ─────────────── 22:41 ┐
│  contenu de la page                                                  │
└──────────────────────────────────────────────────────────────────────┘
```

- **Onglets** en haut, toujours visibles : nom de l'outil, agents en cours (●), qui attend (⧗, orange). On change de page en touchant un onglet (et en glissant horizontalement : mon choix, cohérent avec le rond).
- **Tout** (accueil) : quotas de tous les fournisseurs **en pourcentage seul** (gain de place), chacun précédé de sa mascotte ; à gauche la liste compacte de **tous les agents** (pastille couleur du fournisseur, titre, « outil · origine · projet · modèle via fournisseur », état à droite), qui attend d'abord ; à droite la colonne des **notifications** (permission, question, échec, terminé, « +N »).
- **Page d'outil** (Claude Code, opencode) : en-tête avec la **mascotte en grand** et les **quotas en barres** (fenêtres 5 h / 7 j, crédits du mois avec le compteur), courbe des 24 h dessous ; puis une **grille de cartes** de session de l'outil (3 colonnes) : état, titre, projet · branche, origine · modèle · contexte, durée, « via Copilot » quand le fournisseur n'est pas celui que l'outil évoque.

### Les mascottes

Reprises **au pixel près** de v1.4.0 (`git show v1.4.0:firmware/src/ui/claude_logo.cpp`, `copilot_logo.cpp`) :

- Claude : mascotte de Claude Code, 16 × 5 pixels (pixels deux fois plus hauts que larges), orange `#D85A30`, marche sur place (4 images de 150 ms) et cligne (toutes les 20 images).
- Copilot : mascotte de Copilot CLI, 22 × 18 pixels, tête `#C875D1`, lunettes `#5AB6D7`, yeux `#63CF91`, regarde à gauche puis à droite (toutes les 4 s) et cligne (toutes les 2,5 s), images de 100 ms.
- Les couleurs des fournisseurs sur tout l'écran viennent des mascottes : Claude `#D85A30`, Copilot `#C875D1`.
- **Réactions** : la mascotte Claude s'arrête et fait clignoter un « ! » orange quand un agent de ce fournisseur attend ; la mascotte Copilot plisse les yeux en rouge quand une fenêtre de son quota est au niveau critique. (Même règle pour chaque mascotte : « attend » et « critique » ; l'auteur a validé ces deux exemples, la généralisation est mon choix.) **« Attend » l'emporte sur « critique »** quand les deux arrivent ensemble (ce qui attend se voit toujours ; mon choix).
- Dessins des réactions, tels que montrés à l'auteur : « ! » = deux colonnes de pixels orange `#F5A623` à droite du corps (colonnes 17–18 d'une grille de 20, barre de 2,6 lignes puis point d'une ligne), clignotant toutes les 3 images, corps immobile pattes au sol ; Copilot fâché = yeux réduits à une ligne (ligne 12) et deux sourcils de deux pixels (ligne 10, colonnes 8–9 et 12–13), en rouge `#E5484D`, sans regard de côté ni clignement.
- **Autres fournisseurs** (openai, google… par opencode) : pas de mascotte ni de couleur à eux ; pastille grise neutre et nom du fournisseur (mon choix, aucun champ de protocole en plus).

### Les huit idées

1. **Compte à rebours** sur ce qui attend : « 3:25 » et une fine barre qui se vide, depuis `remaining_s` (décompté par `Link::countdown`) ; sur la ligne de la page Tout, sur la carte, et dans le détail (« Rendue à l'outil sans décision dans 3:25 »).
2. **Alerte pulsée** : quand une demande apparaît, le bord de l'écran pulse en orange quelques secondes (mon choix : 6 s), avec le son (S23 sur la carte, texte « ♪ » dans le simulateur).
3. **Bandeau « EN PAUSE »** en travers de l'écran quand `paused`, le reste désaturé, Autoriser / Refuser grisés (un appui montre le `result` du serveur).
4. **Mascottes qui réagissent** (ci-dessus).
5. **Économiseur** quand aucun agent ne travaille ni n'attend : écran assombri, heure et quotas en discret, les deux mascottes qui se promènent ; un toucher ou une nouvelle demande le réveille.
6. **Courbe des 24 h** sous les barres des pages d'outil.
7. **Contexte en %** sur les cartes et les lignes (« 84 846 tokens · 42 % »).
8. **Toucher une carte** (ou une ligne de Tout) ouvre son **détail** en grand : outil, titre, projet, branche, modèle, contexte, durée ; si elle attend une permission : la commande exacte en grand, le compte à rebours, **Autoriser** et **Refuser** très écartés ; une question : son texte, « réponse dans l'outil ». Fermer : ✕ ou toucher hors du panneau.

## Ce que le serveur doit ajouter

Le firmware ne recopie aucune règle : les regroupements et états ci-dessous sont calculés côté serveur et ajoutés au protocole v1 (champs nouveaux, ignorés par les afficheurs qui ne les lisent pas ; exemples et `displays/common` mis à jour ensemble, comme l'exige leur test croisé).

| Ajout | Contenu (proposition) | Sert à |
| --- | --- | --- |
| Rubrique **`tools`** | par outil dont la source est en marche : `tool`, `name` (« Claude Code »), `providers` (fournisseurs dont la page montre les quotas : ceux de ses sessions, sinon celui par défaut — claude-code → claude, opencode → copilot), `running`, `waiting`. Les onglets sont **construits depuis cette liste** (Tout + un par outil, dans l'ordre reçu) : un outil désactivé n'a pas d'onglet, un outil futur en aura un sans changer le firmware (mon choix) | onglets, pages d'outil |
| Activité par fournisseur | dans `agents[]` : `activity` = `waiting` (un agent attend) > `running` (un agent travaille) > `idle` (aucun). Le niveau de quota n'y est pas : il est déjà dans `quotas[].windows[].level`, que l'afficheur lit pour ses couleurs (mon choix : deux axes, pas un `mood` mêlé) | animation et réactions des mascottes |
| **Contexte en %** | `context` reste le texte ; `context_percent` (−1 inconnu). Taille de fenêtre : celle que l'outil rapporte quand il la donne (opencode), sinon une table par **préfixe de modèle** dans la config avec des valeurs par défaut livrées (200 000 pour `claude-`) ; confirmé par l'auteur en S22 (`context.windows`, champ texte dans Réglages). Un calcul au-dessus de 100 % (session à 1 M de contexte non reconnue) donne −1 plutôt qu'un chiffre faux (mon choix) | idée 7 |
| **Historique 24 h** | par fenêtre de quota : `history` = une vingtaine de points (pourcentage arrondi, un par heure, ou par 72 min pour tenir) ; rubrique cochable pour tenir dans la taille | idée 6 |
| Inactivité | rien à ajouter : « aucun agent qui travaille ni attend » se lit dans `tools` / `agents` | économiseur |
| Heure (S22) | `clock_s` : secondes depuis minuit à l'heure locale du serveur, toujours envoyé (-1 inconnu) ; l'écran la fait avancer entre deux instantanés | heure des onglets et de l'économiseur (ajout de l'exécution : ni la carte ni le protocole n'avaient l'heure) |
| Session d'une notification (S22) | `notifications[].session_id` | ouvrir le détail d'une session depuis une notification de fin (sans `request_id`) |

Le pourcentage de la page Tout reprend `value` des fenêtres (« 62 % ») et sa couleur suit `level` : aucune nouveauté.

## Et l'écran rond

Demandé par l'auteur (« voir pour le petit écran au cas où ») ; une refonte du rond (480×480, S24–S26) lui a été montrée sur maquettes et **validée**. Elle garde l'esprit de v1.4.0 (une page par **fournisseur**, glissement, points de page, notifications plein écran, un toucher = suivante, pas de boutons) et y ajoute :

- **Anneaux colorés par niveau** (`normal` vert, `warning` orange, `critical` rouge) au lieu d'une couleur fixe par fenêtre ; anneau extérieur épais = première fenêtre (5 h, ou le mois pour Copilot), anneau intérieur fin = la suivante (7 jours).
- Sous la mascotte et le nom : pastilles **● en cours** et **⧗ attend** (orange), comme les onglets du CrowPanel.
- **Page Agents** en dernier point de page : tous les agents (pastille du fournisseur, titre, état ou compte à rebours), ce qui attend d'abord, « +N au repos ».
- **Notification** plein écran : fond de la sorte (orange pour une permission) qui **pulse** à son arrivée (retiré en S26 à la demande de l'auteur, sur la carte : affichée directement, plus lisible), mascotte du fournisseur avec sa réaction (« ! »), titre, projet, session, début de la commande, et **compte à rebours en anneau** autour du cadran (depuis `remaining_s`), « +N », « toucher : suivante ».
- **Quota critique** : anneau rouge, mascotte Copilot fâchée.
- **Économiseur** : heure au centre, quotas en discret, les deux mascottes qui font le tour du cadran.

- **Mascottes** : le rond les avait déjà. Leur dessin et leur animation deviennent un code LVGL commun aux deux écrans, à une taille de pixel réglable (proposition : `displays/common/ui/`, compilé par les firmwares et les simulateurs, jamais par les tests C++ sans LVGL), au lieu d'une copie par écran.
- **Activité par fournisseur** (`agents[].activity`) et niveaux de quota : servis aux deux écrans ; le rond anime la mascotte du fournisseur affiché avec les mêmes réactions « attend » et « critique ».
- **Rubrique `tools`, historique 24 h, contexte en %** : rubriques ou champs que le rond n'annonce pas ou ne lit pas ; sa fiche ne les reçoit pas, sa taille d'instantané n'en pâtit pas. La page Agents du rond demande la rubrique `sessions` (titres sans détails si `session_details` est décoché) : à ajouter aux rubriques que le rond annonce en S24.
- **Pause** : non montrée en maquette ; mon choix : anneau orange en pointillé et « EN PAUSE » sous le nom.

## Propositions sans réponse de l'auteur

Posées deux fois, restées sans réponse ; retenues ici comme choix par défaut, à corriger à la relecture.

- **Quand une mascotte bouge** (deux écrans) : elle marche ou regarde de côté quand au moins un agent de son fournisseur **travaille** ; immobile quand aucun ne tourne ; **grise** et immobile quand la mesure du quota est périmée ou absente. Le rond perd ainsi le sens de v1.4.0 (animée dès que la mesure était à jour).
- **Effacer une notification sur le CrowPanel** : toucher une notification ouvre le détail de sa session ; pour une fin (terminé, échec), ce détail a un bouton **Acquitter** (`dismiss`). Les permissions et questions ne s'acquittent pas sur le CrowPanel : elles partent quand la demande est traitée (les acquitter ne ferait que les cacher). Le rond garde « toucher = suivante » (`dismiss`).

## Laissé au constructeur

- Tailles exactes de police (20 et 28 générées ; en ajouter selon le rendu : grands pourcentages, titres du détail) et géométrie fine.
- Animation des mascottes : timers LVGL comme v1.4.0, ou une tâche ; coût CPU à mesurer sur la carte (S23).
- Retour à **Tout** après inactivité : délai (mon choix : 1 min sans toucher, sauf détail ouvert d'une demande en cours).
- Nombre de cartes visibles par page d'outil (6 à 3 colonnes ?) et défilement vertical ou « +N ».
- Délai avant l'économiseur (mon choix : 5 min sans agent actif) ; rétroéclairage baissé sur la carte (S23).
- Message plein écran du serveur (`message`) : bandeau comme la pause (mon choix), « Déconnecté » et refus en plein écran (déjà dans la page provisoire), écran de démarrage avec la version et les mascottes (F35).
- Découpage en sessions (proposition) : **S21** pages, onglets, cartes, mascottes animées (avec ce que le protocole donne déjà, `tools` calculé par le serveur dans la même session) ; **S22** détail et Autoriser / Refuser, compte à rebours, alerte, pause, notifications, réactions des mascottes, économiseur ; contexte en % et historique 24 h côté serveur dans S22 ou une session à part prise sur la marge.
