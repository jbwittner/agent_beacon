# S32 — CrowPanel en style terminal : sessions récentes, page d'outil, détail — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (choisi par l'auteur : exécution ici). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** champ `recent` calculé par le serveur et sessions au repos récentes en gris sur le CrowPanel, page d'outil en style terminal sans courbes, détail façon boîte de permission qui se ferme dès qu'un geste part, résultat dans la barre d'état.

**Architecture:** la règle des 10 min vit dans `server/internal/display` et part dans l'instantané (`sessions[].recent`) ; l'écran ne fait que la lire. La logique du geste reste dans `displays/common/detail_state.*` (testée sans LVGL) : fermer la vue n'oublie plus le geste envoyé, son résultat est lu par la barre d'état. Les pages et le détail réutilisent les primitives de S31 (`ui/tui.*`, placement par colonnes, sans flex).

**Tech Stack:** Go (serveur), C++17, LVGL 9.5, scénarios et captures du simulateur.

**Spec:** [docs/superpowers/specs/2026-12-10-crowpanel-tui-design.md](../specs/2026-12-10-crowpanel-tui-design.md) — sections « Sessions au repos », « Détail et décision », « Courbes », « Structure (piste A) ».

## Global Constraints

- Français pour commentaires, textes d'écran, docs ; journaux série ASCII.
- « Le serveur décide, l'afficheur dessine » : la règle des 10 min est côté serveur ; textes du serveur affichés tels quels.
- Palette et primitives de S31 (`tui::*`), corps 14 px, `kLine` 21, zones tactiles ≥ 40 px, Autoriser et Refuser à plus de 400 px (`static_assert` gardé).
- Positions des boutons du détail inchangées (Autoriser centre (196, 500), Refuser et Acquitter (828, 500), fermer (922, 80)) : les scénarios les touchent.
- Pas de flex ni `lv_obj_update_layout` dans les pages refaites (mesuré en S31).
- Jamais d'autorisation implicite ; un geste qui ne part pas laisse le détail ouvert avec sa raison.
- Après chaque changement : `./dev.sh test` (serveur touché) ou `./dev.sh test-common` ; captures `./dev.sh captures crowpanel-p4`.

## Review Focus

1. **Deux appuis rapprochés** (Autoriser sur A, puis ouvrir B et Autoriser avant le `result` de A) : B ne part pas, son détail reste ouvert avec « décision précédente en cours » (test tâche 3).
2. **Lien perdu pendant l'attente d'un résultat** : plus de « envoi… » orphelin dans la barre d'état, tout est oublié (test tâche 3, `reset`).
3. **Session finie depuis 9 min 59 s puis 10 min** : listée puis plus listée, sans que l'écran ait d'horloge à lui (test serveur tâche 1).
4. **Page d'outil sans quota mesuré pour un fournisseur, quota illisible, jeton expiré (`detail`)** : une ligne lisible, rien qui dépasse (scénario `crowpanel.txt`, captures tâche 6).
5. **Résultat qui arrive détail fermé, pendant qu'un autre détail est ouvert** : il s'affiche dans la barre d'état, jamais dans l'autre détail (test tâche 3).

---

### Task 1: Champ `recent` côté serveur

**Files:**
- Modify: `server/internal/display/activity.go` (constante, fonction), `server/internal/display/display_test.go`
- Modify: `server/internal/protocol/snapshot.go:111-133,369-375` (champ, remplissage)
- Modify (régénérés) : `protocol/examples/snapshot-*.json` ; `protocol/README.md` (tableau Session)

**Interfaces:**
- Produces: `const RecentRest = 10 * time.Minute` ; `func Recent(s core.Session, now time.Time) bool` — vrai si `s.State` est `done` ou `failed` et `now - activité < RecentRest`, activité = `s.Activity`, sinon `s.Updated` si `Activity` est nul ; `protocol.Session.Recent bool` `json:"recent"` (après `Via`).

- [ ] **Step 1: Test qui échoue** (`display_test.go`) : `TestRecent` en table — running récent → faux ; done il y a 9 min 59 s → vrai ; done il y a 10 min → faux ; failed il y a 1 min → vrai ; done, `Activity` nul et `Updated` il y a 2 min → vrai.
- [ ] **Step 2:** `cd server && go test ./internal/display -run TestRecent` — Expected : FAIL (indéfini).
- [ ] **Step 3:** Implémenter `Recent` ; remplir `Recent: display.Recent(s.Session, in.Now)` dans `snapshot.go`.
- [ ] **Step 4:** `cd server && go test ./internal/protocol -update && go test ./...` — Expected : PASS ; relire le diff des exemples (seul `recent` s'ajoute).
- [ ] **Step 5:** README : ligne `recent` du tableau Session (« vrai pour une session au repos depuis moins de 10 min (fin de son dernier tour), calculé par le serveur ; les écrans qui ne le lisent pas l'ignorent »).
- [ ] **Step 6: Commit** `feat: sessions au repos récentes dans l'instantané (S32)`.

### Task 2: Lecture côté écran et compteurs

**Files:**
- Modify: `displays/common/protocol.h:90-95`, `displays/common/protocol.cpp` (lecture), `displays/common/tests/test_protocol.cpp` (le champ lu des exemples)
- Modify: `displays/common/tui_text.{h,cpp}`, `displays/common/tests/test_tui_text.cpp`

**Interfaces:**
- Produces: `Session::recent` (`bool`, absent = faux) ; `bool is_listed(const Session& x)` = `is_active(x) || x.recent` ; `status_counts` : `resting` ne compte plus les sessions `recent` (elles sont listées).

- [ ] **Step 1: Tests qui échouent** : `test_protocol` vérifie `recent` sur une session de l'exemple ; `tui_listees` (`is_listed` : done récent vrai, done non récent faux, running vrai) ; `tui_barre_etat` : une session `done` + `recent` ne compte pas dans « au repos ».
- [ ] **Step 2:** `./dev.sh test-common` — Expected : échec (champ absent).
- [ ] **Step 3:** Lire `recent` (optionnel) ; `is_listed` ; `status_counts`.
- [ ] **Step 4:** `./dev.sh test-common` — Expected : PASS.
- [ ] **Step 5: Commit** `feat: sessions récentes lues par les écrans (S32)`.

### Task 3: Le geste survit à la fermeture du détail

**Files:**
- Modify: `displays/common/detail_state.{h,cpp}`, `displays/common/tests/test_detail_state.cpp`

**Interfaces:**
- Produces:
  - `void close()` — ferme la vue seulement (session, notification) ; le geste en cours, le retour et `decided` restent.
  - `void reset()` — oublie tout (lien perdu).
  - `decide` / `dismiss` pendant l'attente d'un `result` : rien n'est envoyé, retour `Link::Gesture::NotSent`, texte « Décision précédente en cours. » (au lieu de `Sent`).
  - `enum class Tone { Neutral, Ok, Error };` `Tone tone(uint64_t now_ms) const;`
  - `std::string status(uint64_t now_ms) const;` — texte de la barre d'état : « envoi… · <titre> » pendant l'attente, puis 3 s « ✓ Autorisée · <titre> », « ✗ Refusée · <titre> », « ✓ Acquittée · <titre> », « ✗ <texte du serveur> · <titre> » (Error), « Pas de réponse du serveur · <titre> » (Error) ; vide sinon. `<titre>` = titre de la session de la demande (`session_title`, sinon `request.session`), relevé à l'envoi.
  - `feedback(now, subject)` garde son rôle pour le détail ouvert (raison d'un geste qui n'est pas parti).

- [ ] **Step 1: Tests qui échouent** :

```cpp
TEST(detail_ferme_le_geste_continue) {  // envoi, fermeture, résultat → barre d'état
  Bench b;
  b.d.open_session("claude-code/sess-1");
  CHECK(b.d.decide(b.link, kAllowOnce, b.now) == Link::Gesture::Sent);
  b.d.close();
  CHECK(!b.d.is_open() && b.d.busy());
  CHECK_EQ(b.d.status(b.now), std::string("envoi\xE2\x80\xA6 · Protocole des afficheurs"));
  b.d.on_result(Result{"decision", "claude-code/toolu_01ABCD", true, ""}, b.now);
  CHECK_EQ(b.d.status(b.now), std::string("\xE2\x9C\x93 Autoris\xC3\xA9""e · Protocole des afficheurs"));
  CHECK(b.d.tone(b.now) == DetailState::Tone::Ok);
  CHECK_EQ(b.d.status(b.now + 3000), std::string(""));
}
TEST(detail_un_geste_a_la_fois) {  // second appui pendant l'attente : rien ne part
  // … décide sur sess-1, ouvre la notification de la question, decide → NotSent, 1 seul envoi,
  // feedback == « Décision précédente en cours. »
}
TEST(detail_lien_perdu_oublie_tout) {  // reset : plus de busy, status vide
}
```

  Adapter les tests existants : `detail_acquitter_une_fin` (fermer n'oublie plus : `reset` le fait), `detail_un_seul_envoi_puis_resultat` (appuis répétés → `NotSent`), textes « Autorisé » → `status`.
- [ ] **Step 2:** `./dev.sh test-common` — Expected : échecs sur les nouveaux tests.
- [ ] **Step 3:** Implémenter.
- [ ] **Step 4:** `./dev.sh test-common` — Expected : PASS.
- [ ] **Step 5: Commit** `feat: le geste du détail survit à sa fermeture (S32)`.

### Task 4: Détail façon boîte de permission, fermé dès l'appui

**Files:**
- Modify: `displays/crowpanel-p4/ui/detail.{h,cpp}` (réécrit), `displays/crowpanel-p4/ui/screen.cpp` (barre d'état : `detail_.status`, `reset` à la perte du lien)

**Interfaces:**
- Consumes: `DetailState::close/reset/status/tone` (tâche 3), `tui::*`.
- Produces: même interface `DetailView` ; constantes de boutons inchangées.

- [ ] **Step 1:** Panneau plein écran sur `lv_layer_top` (fond `tui::kBg` opaque, pas de voile semi-transparent) : cadre bleu-gris (`tui::kBlue`) arrondi, en tête `request.title` et `request.label` (sinon état et `session.label`), « esc » en haut à droite (zone (894, 52, 56 × 56)) ; commande `request.text` en 20 px (`beacon_font_20` faute de chasse fixe 20 px) sur fond `#161616`, `request.description` dessous en `kDim` ; session : titre (gras), « projet · branche · modèle · contexte · depuis » ; compte à rebours « rendue à l'outil sans décision dans 3:24 » + barre (`text_bar` du reste, ambre) mis à jour sur place ; boutons « ❯ 1. Autoriser » (bordure `kAllow`) et « 2. Refuser » (bordure `kRed`), 220 × 72 aux mêmes places ; question : texte et « réponse dans l'outil », sans bouton ; notification terminé / échec : « Acquitter ». Pendant l'attente d'un autre geste (`busy`) : boutons grisés et « décision précédente en cours ». Raison d'un geste qui n'est pas parti : `feedback` en rouge au-dessus des boutons.
- [ ] **Step 2:** Rappels : `decide` / `dismiss` → `Sent` : `state->close()` puis `hide()` ; sinon rien (la raison s'affiche).
- [ ] **Step 3:** Barre d'état (`Screen`) : quand `detail_.status(now)` n'est pas vide, il remplace la partie gauche (`└ ` + texte, `kText`, `kRed` si `Error`), mis à jour sur place à chaque tour (pas de reconstruction de page) ; `detail_.reset()` quand la liaison n'est plus `Linked`.
- [ ] **Step 4:** `./dev.sh captures crowpanel-p4 -o .build/captures/s32 displays/scenarios/crowpanel-detail.txt` — Expected : `detail-permission`, `detail-question`, `detail-pause` montrent le nouveau détail ; `detail-envoye` / `detail-autorise` montrent la page avec « └ envoi… » puis « └ ✓ Autorisée · Protocole des afficheurs » ; `detail-glissement` : rien d'envoyé.
- [ ] **Step 5: Commit** `feat: détail façon boîte de permission, fermé dès l'appui (S32)`.

### Task 5: Sessions récentes sur la page Tout

**Files:**
- Modify: `displays/crowpanel-p4/ui/page_all.cpp`
- Modify: `displays/scenarios/crowpanel-charge.txt` (une session `done` + `recent`, une `failed` + `recent`)

- [ ] **Step 1:** Liste = `is_listed`, ordre du serveur (actives d'abord, puis les fins) ; légende « agents en cours · N » (N = actives) ; ligne récente : `○` (ou `✗` rouge pour `failed`) en `kDim`, titre `kDim` (`fill`), à droite `state_label` (`kDim`, `kRed` pour `failed`) ; sous-ligne comme les autres.
- [ ] **Step 2:** Captures `crowpanel.txt` et `crowpanel-charge.txt` : relire (récentes en bas, grises ; « N au repos » sans elles).
- [ ] **Step 3: Commit** `feat: sessions au repos récentes sur la page Tout (S32)`.

### Task 6: Page d'outil en style terminal, sans courbes

**Files:**
- Modify: `displays/crowpanel-p4/ui/page_tool.{h,cpp}` (réécrit), `displays/crowpanel-p4/ui/screen.cpp` (zone nue comme Tout)
- Modify: `displays/crowpanel-p4/ui/hello.h` (sans `quota_history`), `protocol/examples/hello-crowpanel-p4.json`, `snapshot-crowpanel-p4.json` (`go test ./internal/protocol -update`), `protocol/README.md` (passages qui lient `quota_history` au CrowPanel)
- Modify: `displays/scenarios/crowpanel-repos.txt` si une capture `courbes` n'a plus d'objet (la retirer, et de la doc)

- [ ] **Step 1:** Cadre « abonnement <nom du fournisseur> » par fournisseur de `tool.providers` (placement calculé) : mascotte, une ligne par fenêtre (légende, `text_bar`, valeur, reset ou compteur), puis `q.refresh` en `kDim` ; `q.detail` en ambre sur sa ligne ; quota illisible : titre du serveur ; pas de mesure : « <nom> : pas de quota suivi ».
- [ ] **Step 2:** Cadre « sessions en cours · N » : `is_listed` de l'outil, trois lignes par session (zone de 69 px) : état + titre + à droite « attend 3:24 » (ambre, compte à rebours en place) ou durée ; « projet · branche · origine · modèle » + `via` ; « contexte » + `text_bar(context_percent)` + « 42 % » (rien si -1) et, pour une demande, « └ <titre de la demande> <texte> » en ambre (`fill`) ; récentes en gris comme sur Tout ; « +N ».
- [ ] **Step 3:** `hello.h` et exemples ; `./dev.sh test` — Expected : PASS (les tests C++ comparent `hello.h` aux exemples).
- [ ] **Step 4:** Captures de tous les `crowpanel*.txt` dans `docs/afficheurs/crowpanel-p4/` ; relire `claude-code`, `claude-code-plein`, `opencode`, `opencode-openai`, `jeton-expire-outil`.
- [ ] **Step 5: Commit** `feat: page d'outil en style terminal, sans courbes (S32)`.

### Task 7: Doc

**Files:**
- Modify: `ROADMAP.md` (S32 coché), `docs/decisions.md` (D77 sessions au repos 10 min, D78 détail fermé dès l'appui, D79 pas de courbes sur le CrowPanel), `docs/afficheurs/crowpanel-p4.md` (détail, page d'outil, barre d'état, captures), `docs/afficheurs/commun.md` (`detail_state`, `tui_text`), `docs/serveur.md` (`display.Recent`), `CLAUDE.md`

- [ ] **Step 1:** Écrire (français, sans attribution).
- [ ] **Step 2:** `./dev.sh test` — Expected : PASS.
- [ ] **Step 3: Commit** `docs: CrowPanel en style terminal, S32`.
