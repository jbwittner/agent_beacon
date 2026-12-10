# S33 — CrowPanel en style terminal : écrans secondaires — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (exécution ici, choisie par l'auteur). Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** démarrage, Déconnecté, refus, pause, message du serveur et économiseur dans le style terminal ; plus aucune trace de l'ancienne allure sur le CrowPanel ; vérification sur la carte.

**Architecture:** même code `ui/` (LVGL + `displays/common`), primitives `ui/tui.*` de S31 ; une police à chasse fixe de 48 px limitée aux chiffres pour l'heure de l'économiseur ; Montserrat ne garde que la taille 20 (commande du détail).

**Tech Stack:** C++17, LVGL 9.5, `dev.sh fonts`, scénarios et captures, ESP-IDF pour la carte.

**Spec:** [docs/superpowers/specs/2026-12-10-crowpanel-tui-design.md](../specs/2026-12-10-crowpanel-tui-design.md) — section « Écrans secondaires ».

## Global Constraints

- Pas de voile semi-transparent plein écran (coûteux en PSRAM, mesuré en S31) : cadres opaques sur fond uni.
- Palette Sobre, `tui::kLine` 21, textes du serveur tels quels, français, journaux ASCII.
- Le point de vie (pulsation chaque seconde) reste au-dessus de tout.
- Scénarios existants (`crowpanel-demarrage.txt`, `crowpanel-alertes.txt`, `crowpanel-repos.txt`) gardés, captures régénérées.

## Review Focus

1. **Déconnecté après une session de travail** : le cadre dit « Déconnecté » sans ambiguïté, la page dessous ne peut pas être touchée.
2. **Message du serveur de 200 caractères** : deux lignes au plus, coupé par « … », ne cache pas la barre d'état.
3. **Pause pendant qu'un détail est ouvert** : boutons grisés (S32) et pause visible.
4. **Économiseur puis réveil** : le toucher qui réveille n'ouvre rien dessous.
5. **Démarrage sans heure ni quotas** : rien de vide qui ressemble à une panne.

---

### Task 1: Police 48 px pour l'heure

**Files:** `dev.sh` (`fonts` : troisième colonne facultative `chiffres` dans `ui/fonts/mono` → plage `0x20,0x30-0x3A`, pas de symboles), `displays/crowpanel-p4/ui/fonts/mono` (+ `48 Regular chiffres`), `ui/fonts/fonts.h`, `ui/fonts/beacon_mono_48.c` (généré).

- [ ] `./dev.sh fonts crowpanel-p4` — Expected : `beacon_mono_48.c` écrit, les autres inchangés.
- [ ] Commit `feat: police 48 px à chasse fixe pour l'heure (S33)`.

### Task 2: Démarrage, Déconnecté, refus

**Files:** `displays/crowpanel-p4/ui/screen.{h,cpp}` (plein écran).

- [ ] Le plein écran devient un cadre opaque centré (720 × 240) sur un fond transparent qui absorbe les touchers (la page reste visible derrière, intouchable) ; démarrage : fond opaque (pas encore de page), légende « agent-beacon », les deux mascottes qui bougent, `modèle · firmware <v>`, l'identifiant, « * en attente du serveur… » ; Déconnecté : bordure rouge, « ✗ Déconnecté », « en attente du serveur Agent Beacon sur le port USB » ; refus : bordure rouge, « ✗ Refusé par le serveur », le texte du serveur (retour à la ligne, coupé).
- [ ] Captures `crowpanel-demarrage.txt` et `crowpanel.txt` (refus) relues ; commit `feat: démarrage, Déconnecté et refus en style terminal (S33)`.

### Task 3: Pause et message du serveur

**Files:** `displays/crowpanel-p4/ui/screen.{h,cpp}`.

- [ ] Pause : plus de voile ni de bandeau en travers ; « ‖ EN PAUSE » ambre gras dans un cadre ambre de 40 px dans la rangée des onglets, après le dernier onglet (le texte « aucune décision acceptée » dans la barre d'état à la place de l'aide) ; les boutons du détail sont déjà grisés (S32).
- [ ] Message : bande au-dessus de la barre d'état (cadre ambre, fond `kBg`, texte ambre à chasse fixe, deux lignes au plus coupées par « … »), seulement quand `message` n'est pas vide.
- [ ] Captures `crowpanel-alertes.txt` relues ; commit `feat: pause et message du serveur en style terminal (S33)`.

### Task 4: Économiseur

**Files:** `displays/crowpanel-p4/ui/saver_view.cpp`.

- [ ] Fond `tui::kBg`, heure HH:MM en `beacon_mono_48` (`kDim`), ligne des quotas en `beacon_mono_14` (`kDim`, première fenêtre de chaque fournisseur : « Claude 62 % · Copilot 40 % »), mascottes qui marchent (inchangées) ; le toucher de réveil reste absorbé.
- [ ] Captures `crowpanel-repos.txt` relues ; commit `feat: économiseur en style terminal (S33)`.

### Task 5: Ménage des polices

**Files:** `displays/crowpanel-p4/ui/fonts/tailles` (20 seul si 16, 24, 28 ne servent plus), `fonts.h`, `.c` supprimés, `displays/crowpanel-p4/lv_conf.h` (`LV_FONT_MONTSERRAT_48` retiré s'il ne sert plus).

- [ ] `grep` des usages ; `./dev.sh fonts crowpanel-p4` ; simulateur et firmware compilent ; commit `refactor: polices du CrowPanel inutilisées retirées (S33)`.

### Task 6: Carte, doc

- [ ] Toutes les captures du CrowPanel régénérées ; `./dev.sh flash crowpanel-p4` ; vérification sur la carte par l'auteur (une vraie commande autorisée, le détail se ferme).
- [ ] Doc : `ROADMAP.md` (S33 coché, étape 8 terminée), `docs/afficheurs/crowpanel-p4.md` (écrans secondaires, polices), `CLAUDE.md` ; `./dev.sh test` ; commit `docs: CrowPanel en style terminal, S33`.
