# S36 — Détail d'une session sur le CrowPanel (vue transcript) — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (choisi par l'auteur : exécution ici, « jusqu'à la fin »). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** toucher une session sur le CrowPanel montre, quand elle n'a pas de demande, son transcript (prompt, actions, tâches, sous-agents, fichiers, dernière phrase) qui avance ; ouvert depuis une notification terminé / échec, le transcript avec Acquitter.

**Architecture:** `DetailState` dit quelle session demander (`focus_target` : ouverte, sans demande) ; un petit `FocusSync` (common) appelle `Link::focus` quand cette cible change ; l'écran annonce `session_focus`. `DetailView` dessine le champ `focus` de l'instantané (s'il vise la session ouverte) à la place de « Rien en attente », et fait avancer les durées en cours (`since_s` + `count_up`) sans redessiner.

**Tech Stack:** C++17, LVGL 9.5, ESP-IDF 6.1.1 ; Go pour l'exemple de hello.

**Spec:** [docs/superpowers/specs/2026-12-10-detail-session-design.md](../specs/2026-12-10-detail-session-design.md) — « CrowPanel », esquisse, « Tests » (scénario `crowpanel-transcript.txt`, captures), ligne S36.

## Global Constraints

- Style terminal de S31 (`tui::*`, JetBrains Mono 14, `kLine` 21), positions calculées, pas de flex ; glyphes de la police mono seulement (✓ ✗ ● ○ ❯ … ; pas de ⏺).
- Boîte de permission inchangée quand une demande attend (aucun transcript, aucun focus demandé) ; Acquitter et « esc » à leurs places (scénarios).
- Sans champ `focus` pour la session ouverte (serveur ancien, rubrique décochée) : « Rien en attente pour cette session. » comme avant — les captures existantes ne changent pas.
- `Link::focus` hors liaison oublie toute session gardée (relecture S35 : B demandé hors liaison ne doit pas renvoyer A).
- Après chaque tâche : `./dev.sh test-common` ; captures `./dev.sh captures crowpanel-p4` ; à la fin `./dev.sh test`, firmware, flash.

## Review Focus

1. **Liaison perdue détail ouvert, puis retrouvée** : le focus est redemandé pour la session encore ouverte, jamais pour une ancienne (test `FocusSync` + `Link`).
2. **Focus qui arrive pour une autre session que celle ouverte** (focus en retard après un changement) : ignoré, « chargement… » (test de vue par scénario).
3. **Demande qui apparaît pendant que le transcript est montré** : la boîte de permission revient, le focus est retiré (test `focus_target`).
4. **Textes longs, emoji, listes vides** : une ligne coupée par « … », cadres vides absents (scénario `transcript-plein`, `transcript-vide`).
5. **`available: false`** : une ligne grise avec la raison (scénario `transcript-indisponible`).

---

### Task 1: Côté commun — cible du focus et synchronisation

**Files:** `displays/common/detail_state.{h,cpp}` (`focus_target`, `FocusSync`), `displays/common/link.cpp` (`focus` hors liaison oublie), `displays/common/tests/test_detail_state.cpp`, `displays/common/tests/test_link.cpp`.

**Interfaces:** `std::string DetailState::focus_target(const Snapshot& s)` — id de la session ouverte quand la vue n'a pas de demande, sinon vide ; `class FocusSync { public: void sync(Link& link, const std::string& target); }` — n'appelle `link.focus` que si la cible diffère de la dernière envoyée avec succès (`Sent`) ; refait l'essai au tour suivant sinon.

- [ ] Tests qui échouent : `detail_cible_focus` (session sans demande → id ; avec permission → vide ; fermé → vide ; ouverte depuis une notification terminé → sa session) ; `focus_sync` (envoie une fois, rien au tour suivant ; nouvelle cible → nouvel envoi ; `NotLinked` → réessaie au tour suivant) ; `liaison_focus_oublie_hors_liaison` (A envoyé, liaison perdue, `focus(B)` → NotLinked, au retour aucun focus renvoyé par la liaison).
- [ ] `./dev.sh test-common` — Expected : échec.
- [ ] Implémenter ; `./dev.sh test-common` — Expected : vert.
- [ ] Commit `feat(afficheurs): focus demandé par le détail ouvert (S36)`.

### Task 2: Vue transcript du CrowPanel, hello

**Files:** `displays/crowpanel-p4/ui/detail.{h,cpp}`, `displays/crowpanel-p4/ui/screen.{h,cpp}` (`FocusSync` dans la boucle), `displays/crowpanel-p4/ui/hello.h` (`session_focus`), `protocol/examples/hello-crowpanel-p4.json` + `server/internal/protocol/protocol_test.go` (liste du CrowPanel), test C++ du hello.

Disposition (écran, cadre 968×542 en 28,22) : en-tête y 66 (état · origine, mode à droite) ; session y 112 (titre) et 133 (projet · branche · modèle · contexte · via) ; « ❯ prompt » y 166, deux lignes ; « ● dernière phrase » y 214 ; colonnes y 250 : « actions » (x 52, 440 px, 5 lignes) et « tâches · 3/7 » (x 520, 440 px, 5 lignes + « +N ») ; y 376 : « sous-agents · N » (2 lignes) et « fichiers · N » (3 lignes) ; cadres vides absents ; `available: false` → raison grise y 250 ; focus d'une autre session ou pas encore reçu alors que la rubrique est envoyée → « * chargement… ». Durées en cours mises à jour sur place.

- [ ] Implémenter ; `./dev.sh test` (exemple de hello) et `./dev.sh test-common` — Expected : vert.
- [ ] Commit `feat(crowpanel): transcript dans le détail d'une session (S36)`.

### Task 3: Scénario et captures

**Files:** `displays/scenarios/crowpanel-transcript.txt`, `docs/afficheurs/crowpanel-p4/transcript*.png`, `server/internal/scenario` (le scénario est vérifié par ses tests).

- [ ] Scénario : instantané de départ (exemples) avec focus sur une session sans demande ; ouvrir par la ligne d'agent ; `@shot transcript` ; focus plein (textes longs, emoji) `transcript-plein` ; listes vides `transcript-vide` ; `available:false` `transcript-indisponible` ; fin ouverte par sa notification avec focus `transcript-termine`.
- [ ] `./dev.sh captures crowpanel-p4 -o docs/afficheurs/crowpanel-p4 displays/scenarios/crowpanel-transcript.txt` ; relire chaque image ; captures existantes régénérées inchangées (`git status`).
- [ ] `./dev.sh test` (scénarios lus par les tests) — Expected : vert. Commit.

### Task 4: Carte et fiche

- [ ] `./dev.sh firmware crowpanel-p4` puis `./dev.sh flash crowpanel-p4` ; la carte se relie.
- [ ] Cocher `session_focus` dans la fiche du CrowPanel (`afficheurs.json`, adopté par le serveur à chaud).
- [ ] Vérifier dans le journal du service que le focus arrive quand l'auteur touche une session ; l'auteur regarde la carte.

### Task 5: Doc et fin

- [ ] `docs/afficheurs/crowpanel-p4.md` (vue transcript, captures), `docs/afficheurs/commun.md` (`focus_target`, `FocusSync`), `ROADMAP.md` (S36 coché, étape 9 terminée), `CLAUDE.md`, conception (S36 fait).
- [ ] `./dev.sh test` ; commit ; relecture finale ; corrections.
