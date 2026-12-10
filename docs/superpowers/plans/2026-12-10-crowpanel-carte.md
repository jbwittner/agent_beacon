# CrowPanel sur la carte (S23) — plan d'implémentation

> **Pour les agents :** sous-compétence requise : superpowers:subagent-driven-development (recommandée) ou superpowers:executing-plans, tâche par tâche. Les étapes se cochent (`- [ ]`).

**But :** faire tourner sur la vraie CrowPanel V1.3 la mise en page du simulateur, avec tactile, son, démarrage, rétroéclairage, et reflasher sans arrêter le service.

**Architecture :** un projet ESP-IDF `displays/crowpanel-p4/firmware/` compile `ui/` et `displays/common/` tels quels plus un peu de code de carte (pilotes, UART, audio). Ce qui se teste sans matériel va dans `displays/common/` (carillons, assemblage des lignes de sortie) ou dans `ui/` (écran de démarrage, visible au simulateur). Le serveur gagne « libérer / reprendre un port » par jeton, dont se sert `./dev.sh flash`.

**Technologies :** ESP-IDF 6.1.1, LVGL 9.5.0, `esp_lcd_ek79007` 2.0.2, `esp_lcd_touch_gt911` 1.2.2, `esp_lvgl_port` 2.9.3 ; C++17 ; Go 1.27 (serveur) ; bash (`dev.sh`).

**Conception :** [`docs/superpowers/specs/2026-12-10-crowpanel-carte-design.md`](../specs/2026-12-10-crowpanel-carte-design.md) — à lire avec ce plan.

## Contraintes globales

- Commentaires, textes d'écran et docs en **français** ; journaux série en **ASCII**.
- `displays/common/` : C++17, **aucune dépendance, jamais de cmake** ; compilé par `dev.sh` (`COMMON_SRC`) et par `displays/sim.mk` (joker sur `displays/common/*.cpp`).
- Serveur : aucune dépendance, **pas de cgo**.
- Outils du poste en Go ou shell, **pas de Python à nous** ; `dev.sh` n'installe rien.
- Protocole v1 **inchangé** ; `max_bytes` de la carte 32 768.
- Matériel V1.3 : DSI EK79007 1024×600 `swap_bytes = false` ; rétroéclairage LEDC GPIO 31, 30 kHz ; GT911 SDA 45 / SCL 46 / RST 40 / INT 42 ; ampli NS4168 : WS 21, BCLK 22, DOUT 23, pas de MCLK, commande GPIO 30 (active basse à confirmer), LDO4 3,3 V et LDO3 2,5 V avant l'I2S ; CH340K `1A86:7522`, flash 921 600 bauds.
- **Une seule configuration de LVGL** : `displays/crowpanel-p4/lv_conf.h` (réglages du poste sous `BEACON_SIM`).
- Jamais d'autorisation implicite : seul un appui relâché sur Autoriser décide (`detail_state`, inchangé).
- Chaque tâche livre code + tests + doc.
- Après `server/` : `./dev.sh test` ; après `displays/` : `./dev.sh test-common`, et `./dev.sh e2e sim` si la liaison change.
- Commits sur `main`, un par tâche, message en français au format du dépôt (`feat:`, `fix:`, `docs:`), terminé par `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` ; pas de push sans demande.

## Points de vigilance (relecture)

1. **Ligne de journal au milieu d'un instantané** : un `ESP_LOGI` d'une autre tâche pendant l'écriture d'une ligne du protocole ne doit jamais couper ni l'une ni l'autre → `LineOut` (tâche 4) assemble par lignes entières ; test `line_out_fragments_entrelaces`.
2. **Port rebranché pendant le flash** : la reprise trouve un port qui n'est plus « libéré » (rebrancher lève le blocage) → `ResumePort` renvoie `ErrNotReleased`, `dev.sh` l'affiche en avertissement sans masquer le code de sortie du flash ; test `TestManagerResumePortNotReleased`.
3. **`acces.json` resté là après un plantage du serveur** : le serveur ne répond pas → traité comme « pas de serveur », flash direct (rien ne tient le port) ; `agent-beacon afficheur` sort avec le code 3 ; test `TestAfficheurUnreachable`.
4. **Rafale de notifications** : plusieurs sons demandés d'affilée ne doivent ni bloquer l'écran ni s'accumuler sans fin → file audio courte, les suivants ignorés ; sorte inconnue = silence ; test `chime_sorte_inconnue_silence`.
5. **Port désigné par son jumeau** (`/dev/tty.wchusbserialX` au lieu de `/dev/cu.…`) → même port ; test `TestManagerReleasePortTwin`.

---

### Task 1 : carillons (`displays/common/chime.*`)

**Fichiers :**
- Créer : `displays/common/chime.h`, `displays/common/chime.cpp`
- Créer : `displays/common/tests/test_chime.cpp`
- Modifier : `dev.sh` (`COMMON_SRC` : ajouter `displays/common/chime.cpp`)
- Modifier : `docs/afficheurs/commun.md` (section « Carillons »)

**Interfaces :**
- Produit :
  ```cpp
  namespace beacon {
  struct Note { uint16_t hz; uint16_t ms; uint16_t gap_ms; };   // hz 0 = silence
  // chime_notes : le carillon d'une sorte de notification (« permission »,
  // « question », « failed », « done ») ; vide pour une sorte inconnue.
  std::vector<Note> chime_notes(std::string_view kind);
  // ChimePlayer : échantillons 16 bits mono d'un carillon, par morceaux.
  class ChimePlayer {
   public:
    ChimePlayer(uint32_t sample_rate, int16_t amplitude);
    void start(std::string_view kind);          // remplace un carillon en cours
    size_t fill(int16_t* out, size_t n);        // écrit au plus n échantillons, rend le nombre écrit ; 0 = fini
    bool playing() const;
  };
  }
  ```
- Valeurs : 16 000 Hz (comme l'exemple Elecrow), attaque et extinction de 5 ms par note (rampe linéaire). Carillons de départ (réglés à l'oreille à la tâche 5) : permission = trois notes montantes 880 → 1175 → 1568 Hz, 90 ms, 40 ms entre ; question = deux notes 988 → 1319 Hz, 90 ms ; failed = deux notes descendantes 659 → 440 Hz, 180 ms ; done = une note 1319 Hz, 60 ms.

- [ ] **Étape 1 : écrire les tests qui échouent** (`test_chime.cpp`)
  - `chime_sortes_connues` : `chime_notes("permission").size() == 3`, `("question") == 2`, `("failed") == 2`, `("done") == 1` ; permission montante (`hz` strictement croissant), failed descendante.
  - `chime_sorte_inconnue_silence` : `chime_notes("autre").empty()` ; `ChimePlayer p(16000, 8000); p.start("autre"); p.playing() == false; p.fill(buf, 256) == 0`.
  - `chime_longueur` : longueur d'un carillon = somme des `ms` des notes + somme des `gap_ms` **entre** les notes (pas après la dernière) ; pour `done` (une note de 60 ms) le total rendu par des `fill(buf, 100)` successifs vaut `16000 * 60 / 1000 = 960` échantillons, puis `fill` rend 0 et `playing()` est faux.
  - `chime_sans_claquement` : premier et dernier échantillon de chaque note `|v| <= amplitude / 10` ; aucun échantillon `> amplitude`.
  - `chime_remplace` : `start("done")`, un `fill`, puis `start("permission")` → la suite rend la longueur entière de permission.
- [ ] **Étape 2 : lancer** `./dev.sh test-common` → échec de compilation (`chime.h` absent).
- [ ] **Étape 3 : écrire `chime.h` / `chime.cpp`** selon l'interface ; sinus calculé par `std::sin` sur une phase accumulée (le P4 a une FPU), sans allocation dans `fill`.
- [ ] **Étape 4 : lancer** `./dev.sh test-common` → tous verts (dont les 59 existants).
- [ ] **Étape 5 : doc** : `docs/afficheurs/commun.md`, section « Carillons » (sortes, notes, règle de la rampe, sorte inconnue = silence) ; ligne `chime.*` dans le tableau des fichiers.
- [ ] **Étape 6 : commit** `feat: carillons des notifications dans displays/common`.

### Task 2 : écran de démarrage, hello commun et économiseur exposé (`ui/`)

**Fichiers :**
- Créer : `displays/crowpanel-p4/ui/hello.h` (en-tête seul)
- Modifier : `displays/crowpanel-p4/ui/screen.h`, `screen.cpp`
- Modifier : `displays/crowpanel-p4/sim/main.cpp:81` (utilise `crowpanel::hello`)
- Créer : `displays/scenarios/crowpanel-demarrage.txt`
- Modifier : `docs/afficheurs/crowpanel-p4.md` (états : démarrage, Déconnecté) + captures `docs/afficheurs/crowpanel-p4/demarrage.png`, `deconnecte.png`

**Interfaces :**
- Consomme : `Link::hello()` (`displays/common/link.h:75`) pour l'identifiant, le modèle et la version — pas de nouveau réglage d'identité.
- Produit :
  ```cpp
  namespace beacon::crowpanel {
  // hello : ce que la carte et le simulateur annoncent (rubriques, 32 768 octets,
  // peut répondre, sons) ; seuls l'identifiant et la version changent.
  Hello hello(std::string id, std::string firmware);
  class Screen { ... bool saver_on() const; ... };   // économiseur allumé (rétroéclairage, tâche 6)
  }
  ```
- Règle : tant que la liaison n'a **jamais** été `Linked`, `draw` montre le démarrage : titre « Agent Beacon », puis « <model> · firmware <firmware> », « <id> », « En attente du serveur… » et « Le serveur agent-beacon ouvre ce port tout seul. » ; après une première liaison, `Disconnected` montre « Déconnecté » comme aujourd'hui ; `Refused` inchangé.

- [ ] **Étape 1 : scénario** `crowpanel-demarrage.txt` : `@shot demarrage` avant tout message ; l'instantané de `protocol/examples/snapshot-*.json` utilisé par `crowpanel.txt` ; `@shot relie` ; `@wait 31000` ; `@shot deconnecte`. Les tests de `displays/common` lisent tous les `displays/scenarios/*.txt` : `./dev.sh test-common` doit rester vert.
- [ ] **Étape 2 : écrire `hello.h`** ; le simulateur l'utilise (ses options `-id`, `-modele`, `-max-octets`, `-rubriques`, `-sans-reponse`, `-sans-son` modifient ensuite le résultat comme aujourd'hui).
- [ ] **Étape 3 : `Screen`** : membre `bool ever_linked_`, mis à vrai au premier `Linked` ; `draw` choisit démarrage ou Déconnecté ; `saver_on()` rend `saver_.on()` quand la liaison est `Linked`, faux sinon.
- [ ] **Étape 4 : captures** `./dev.sh captures crowpanel-p4 -o .build/captures/crowpanel-p4 displays/scenarios/crowpanel-demarrage.txt` ; regarder `demarrage.png`, `relie.png`, `deconnecte.png` (textes lisibles, rien coupé) ; relancer les captures existantes (`crowpanel.txt`, `crowpanel-detail.txt`, `crowpanel-alertes.txt`, `crowpanel-repos.txt`) et vérifier qu'elles n'ont pas changé (`cmp` avec celles de `docs/afficheurs/crowpanel-p4/`).
- [ ] **Étape 5 : vérifier** `./dev.sh test-common` et `./dev.sh e2e sim` verts.
- [ ] **Étape 6 : doc** : copier `demarrage.png` et `deconnecte.png` dans `docs/afficheurs/crowpanel-p4/`, section « Démarrage et Déconnecté » dans `docs/afficheurs/crowpanel-p4.md`, commande de capture citée.
- [ ] **Étape 7 : commit** `feat: CrowPanel, écran de démarrage`.

### Task 3 : serveur, libérer / reprendre un port

**Fichiers :**
- Modifier : `server/internal/link/manager.go` (après `Retry`, ~l. 361)
- Test : `server/internal/link/manager_test.go`
- Modifier : `server/internal/web/web.go` (routes à jeton, ~l. 228–237), `server/internal/web/afficheurs.go:46` (`DisplayLinks`)
- Test : `server/internal/web/web_test.go`
- Modifier : `server/cmd/agent-beacon/actions.go`, `main.go` (sous-commande), test `main_test.go`
- Modifier : `docs/serveur.md`, `docs/interface.md`, `CLAUDE.md`

**Interfaces :**
- Produit :
  ```go
  // link
  var ErrUnknownPort = errors.New("port inconnu")      // message complété par le chemin
  var ErrNotReleased = errors.New("port non libéré")
  const ReasonFlash = "libéré pour flasher"
  func (m *Manager) ReleasePort(path string) error   // ferme la liaison (reliée ou en attente du hello), bloque StateReleased, raison ReasonFlash
  func (m *Manager) ResumePort(path string) error    // lève un blocage StateReleased ; sinon ErrNotReleased
  // web
  const DisplayPath = "/api/afficheur"   // {"op":"liberer"|"reprendre","port":"/dev/cu.…"}
  // DisplayLinks gagne ReleasePort(path string) error et ResumePort(path string) error
  ```
- Ports comparés par `samePort` (`manager.go:409`). `ReleasePort` sur un port vu mais sans liaison le bloque aussi. Un écran relié est retiré de `m.ids`. Journal : `afficheur <port> : libéré pour flasher` / `afficheur <port> : repris`.
- Route : mêmes gardes que `/api/pause` (`withToken`), corps ≤ 4 Kio ; 200 `{"ok":true}` ; 400 corps illisible ou `op` inconnu ; 404 `{"error":"port inconnu : <port>"}` ou `ErrNotReleased` ; 503 sans gestionnaire d'afficheurs.
- Sous-commande `agent-beacon afficheur liberer|reprendre <port>` : affiche une ligne française ; **code de sortie 3** si `acces.json` est absent ou le serveur injoignable (sentinelle `errUnreachable` enveloppée par `postAction` et `readAccess` quand le fichier manque ; `main.go:98` sort en 3 si `errors.Is(err, errUnreachable)`, en 1 sinon, comme aujourd'hui), 1 pour un refus ou un usage faux.

- [ ] **Étape 1 : tests du gestionnaire** (sur le banc existant : `net.Pipe`, horloge factice, ouvreur compteur, voir `TestManagerReleaseResume` l. 92)
  - `TestManagerReleasePortLinked` : écran relié → `ReleasePort` ferme la liaison, `Status()` du port = `StateReleased` raison `ReasonFlash`, l'ouvreur n'est plus appelé après plusieurs `tick()` ; `ResumePort` → rouvert.
  - `TestManagerReleasePortWaitingHello` : port ouvert sans `hello` → fermé et bloqué.
  - `TestManagerReleasePortTwin` : port vu `/dev/cu.wchusbserial1` ; `ReleasePort("/dev/tty.wchusbserial1")` réussit.
  - `TestManagerReleasePortUnknown` : `errors.Is(err, ErrUnknownPort)`.
  - `TestManagerResumePortNotReleased` : port libre → `errors.Is(err, ErrNotReleased)` ; port libéré puis débranché et rebranché (relevé sans lui puis avec lui) → `ErrNotReleased`, port rouvert.
- [ ] **Étape 2 : lancer** `cd server && go test ./internal/link/ -run 'ReleasePort|ResumePort'` → échec (méthodes absentes).
- [ ] **Étape 3 : écrire** `ReleasePort`, `ResumePort`, erreurs et constante ; `Release(id)` existant inchangé.
- [ ] **Étape 4 : lancer** les tests du paquet → verts.
- [ ] **Étape 5 : tests web** dans `web_test.go`, sur le modèle de ceux de `/api/dismiss` (l. 821) et des refus communs (l. 592 : ajouter `/api/afficheur` à la liste) : sans jeton 401, avec `Origin` 403, non JSON 415, corps illisible 400, `op` inconnu 400, port inconnu 404 avec le port dans le message, succès 200 et appel vu par le faux `DisplayLinks`.
- [ ] **Étape 6 : écrire** `serveDisplay` et la route ; étendre les faux `DisplayLinks` des tests.
- [ ] **Étape 7 : tests de la sous-commande** (`main_test.go`) : `TestAfficheurUsage` (erreur d'usage, code 1), `TestAfficheurUnreachable` (`AGENT_BEACON_HOME` vers un dossier sans `acces.json`, puis avec un `acces.json` vers un port fermé → code 3), succès contre un `httptest` qui vérifie corps et jeton.
- [ ] **Étape 8 : écrire** la sous-commande (réutilise `postAction`, `actions.go:216`, qui enveloppe désormais `errUnreachable` sur échec de connexion et `acces.json` absent ; les autres sous-commandes en profitent sans changer de comportement visible hors du code 3).
- [ ] **Étape 9 : lancer** `./dev.sh test` → vert.
- [ ] **Étape 10 : doc** : `docs/serveur.md` (sous-commande, `ReleasePort`, route), `docs/interface.md` (route dans la liste des routes à jeton, état « libéré pour flasher » et bouton Reprendre de l'onglet Afficheurs), `CLAUDE.md` (sous-commande dans `cmd/agent-beacon`, route dans `internal/web`).
- [ ] **Étape 11 : commit** `feat: serveur, libérer et reprendre un port d'afficheur`.

### Task 4 : firmware de base, flash et première liaison

**Fichiers :**
- Créer : `displays/common/line_out.h`, `displays/common/line_out.cpp`, `displays/common/tests/test_line_out.cpp` ; `dev.sh` (`COMMON_SRC`)
- Créer : `displays/crowpanel-p4/firmware/CMakeLists.txt`, `sdkconfig.defaults`, `main/CMakeLists.txt`, `main/idf_component.yml`, `dependencies.lock` (généré au premier build, commité), `main/board.h`, `main/board.cpp`, `main/serial.h`, `main/serial.cpp`, `main/main.cpp`
- Modifier : `displays/crowpanel-p4/lv_conf.h` (seulement si la carte l'exige, réglages du poste toujours sous `BEACON_SIM`)
- Modifier : `dev.sh` (`firmware`, `flash`, `monitor`, aide), `.gitignore` (`displays/crowpanel-p4/firmware/main/version.h`)
- Modifier : `docs/afficheurs/crowpanel-p4.md` (matériel, compilation, flashage, journal série, pièges), `CLAUDE.md` (commandes, arborescence)

**Interfaces :**
- Produit (`displays/common/line_out.h`) :
  ```cpp
  namespace beacon {
  // LineOut : assemble des morceaux de texte (vprintf du journal, lignes du
  // protocole) et ne rend que des lignes entières ; une ligne plus longue que
  // max est coupée et terminée par « \n » (le journal ne doit jamais bloquer).
  class LineOut {
   public:
    explicit LineOut(size_t max);
    // add : ajoute un morceau ; appelle emit(ligne) pour chaque ligne complète, saut de ligne compris.
    void add(std::string_view chunk, const std::function<void(std::string_view)>& emit);
  };
  }
  ```
  Le firmware garde **un `LineOut` par source** (journal IDF, sortie standard) et écrit chaque ligne complète, protocole compris, par `uart_write_bytes` sous un seul verrou : une ligne n'est jamais coupée par une autre.
- Firmware : `board::start()` (LDO, DSI, rétroéclairage, GT911, LVGL), `board::backlight(uint8_t percent)` (tâche 6 s'en sert), `serial::start()`, `serial::read(char* buf, size_t n) -> size_t` (non bloquant), `serial::write_line(std::string_view)` ; identifiant `crowpanel-%02x%02x%02x%02x` sur les octets 2 à 5 de `esp_efuse_mac_get_default` ; `version.h` (`BEACON_VERSION`) écrit par `dev.sh` seulement quand il change ; ligne de démarrage `# pret (agent-beacon crowpanel-p4, firmware <v>, id <id>)`.
- `dev.sh` : construit dans `.build/firmware-crowpanel-p4` (`idf.py -B … -D SDKCONFIG=.build/firmware-crowpanel-p4/sdkconfig`) pour garder l'arbre propre ; `flash`/`monitor` suivent la conception (port choisi, libération, `trap` de reprise, refus si le serveur refuse, flash direct si code 3).

- [ ] **Étape 1 : tests de `LineOut`** (`test_line_out.cpp`) : `line_out_entier` (« a\nb\n » → deux lignes), `line_out_morceaux` (« ab », « c\nd » → « abc\n », puis « d » gardé), `line_out_trop_long` (max 8, 20 caractères sans saut → lignes de 8 terminées par « \n »), `line_out_fragments_entrelaces` (deux `LineOut` alimentés en alternance par morceaux → chaque ligne émise est une ligne d'une seule source, intacte).
- [ ] **Étape 2 : lancer** `./dev.sh test-common` → échec ; **écrire** `line_out.*` ; relancer → vert.
- [ ] **Étape 3 : projet IDF** : reprendre `essais/crowpanel-p4/` (sdkconfig sans les réglages LVGL du Kconfig, composants épinglés aux mêmes versions) ; `main/CMakeLists.txt` liste les sources de `../../ui/*.cpp`, `../../ui/fonts/*.c`, `../../../common/*.cpp`, `../../../common/ui/*.cpp` (pas `common/host/`) et les inclusions `../..`, `../../../common`. LVGL lit `displays/crowpanel-p4/lv_conf.h`.
- [ ] **Étape 4 : `board.cpp`** : pilotes de `essais/crowpanel-p4/main/main.c` portés en C++ commenté (écran, GT911 et ses deux adresses, rétroéclairage) ; `esp_lvgl_port` en mode qui laisse une seule tâche toucher LVGL (soit sa tâche + `lvgl_port_lock` autour de la boucle, soit la boucle appelle `lv_timer_handler`).
- [ ] **Étape 5 : `serial.cpp`** : UART0 115 200, tampon de réception ≥ 40 Kio, journal IDF redirigé (`esp_log_set_vprintf`) vers un `LineOut`, écriture sous verrou.
- [ ] **Étape 6 : `main.cpp`** : boucle de `displays/crowpanel-p4/sim/main.cpp:211-221` (lire → `feed`, `tick`, `show`, `lv_timer_handler`) avec `esp_timer_get_time() / 1000` pour l'horloge ; `Link` construit avec `crowpanel::hello(id, BEACON_VERSION)` et un `send` qui appelle `serial::write_line` ; `on_sound` et `on_result` journalisés en attendant la tâche 5.
- [ ] **Étape 7 : `dev.sh firmware crowpanel-p4`** → « Project build complete ». `./dev.sh help` montre `firmware`, `flash`, `monitor`.
- [ ] **Étape 8 : `dev.sh flash` et `monitor`** ; vérifier hors carte : `bash -n dev.sh` ; `./dev.sh flash crowpanel-p4 -port /dev/cu.inexistant` échoue proprement (message, aucun `agent-beacon afficheur reprendre` resté bloqué).
- [ ] **Étape 9 : point d'arrêt carte** (l'auteur est là) : service en marche ; `./dev.sh install` si le service est plus ancien que la tâche 3 ; `./dev.sh flash crowpanel-p4` ; demander à l'auteur : écran de démarrage vu, puis carte reliée (onglet Afficheurs : « Nouvel écran » `crowpanel-…`), sessions réelles affichées, couleurs justes, onglets et glissements au doigt ; `./dev.sh monitor crowpanel-p4` montre `# pret (… firmware <x> …)` avec `x` = `./dev.sh version`, aucune ligne du protocole abîmée dans le journal du serveur ; reflasher avec le service lancé → carte reprise sans geste.
- [ ] **Étape 10 : point d'arrêt carte, décision** : lancer `claude` dans un dossier de test avec les hooks d'Agent Beacon, provoquer une commande qui demande permission ; l'auteur l'**autorise** depuis l'écran → la commande s'exécute, le journal du serveur dit « par afficheur … » ; une seconde est **refusée** → refusée dans Claude. Arrêter le service → « Déconnecté » après 30 s ; le relancer → relié.
- [ ] **Étape 11 : doc** : `docs/afficheurs/crowpanel-p4.md` sections carte (matériel et broches, compilation, flashage et libération du port, journal série, pièges rencontrés) ; `CLAUDE.md` (commandes `firmware`, `flash`, `monitor` ; arborescence `firmware/`, `line_out`) ; `docs/afficheurs/commun.md` (`line_out`).
- [ ] **Étape 12 : commit** `feat: CrowPanel, firmware sur la carte`.

### Task 5 : son

**Fichiers :**
- Créer : `displays/crowpanel-p4/firmware/main/audio.h`, `audio.cpp` ; modifier `main/CMakeLists.txt`, `main/main.cpp`
- Modifier : `displays/common/chime.cpp` (notes réglées à l'oreille), tests si les nombres de notes changent
- Modifier : `docs/afficheurs/crowpanel-p4.md` (son), `docs/essais/crowpanel-p4.md` (case « Son (S23) » cochée, polarité)

**Interfaces :**
- Consomme : `ChimePlayer` (tâche 1), `Screen::on_sound`.
- Produit : `audio::start()` (LDO4/LDO3 par `esp_ldo_acquire_channel`, I2S1 maître standard 16 kHz 16 bits stéréo, WS 21 / BCLK 22 / DOUT 23, GPIO 30 en sortie ampli éteint) ; `audio::play(std::string_view kind) -> bool` (non bloquant, file de 2 ; pleine → faux et ignoré). La tâche audio allume l'ampli, remplit par `ChimePlayer::fill` (mono recopié sur les deux voies), écrit par `i2s_channel_write`, éteint après le dernier échantillon. Constante `kAmpOnLevel` (0 d'après `bsp_audio.c`), amplitude `kAmplitude`.

- [ ] **Étape 1 : écrire `audio.*`** ; `main.cpp` : `screen.on_sound = [](auto& kind){ audio::play(kind); }`.
- [ ] **Étape 2 : `./dev.sh flash crowpanel-p4`.**
- [ ] **Étape 3 : point d'arrêt carte, polarité** : un carillon de test au démarrage (provisoire) ; l'auteur dit s'il l'entend ; sinon inverser `kAmpOnLevel` et reflasher ; figer la valeur, retirer le carillon provisoire.
- [ ] **Étape 4 : point d'arrêt carte, réglage** : rejouer les quatre sortes (`./dev.sh scenario -port <port>` avec un scénario de notifications, service libéré par `./dev.sh` ou `agent-beacon afficheur liberer`) ; l'auteur juge volume et distinction ; ajuster notes et `kAmplitude` dans `chime.cpp` / `audio.cpp` ; `./dev.sh test-common` vert après chaque changement.
- [ ] **Étape 5 : rafale** : scénario avec trois notifications neuves en un instantané puis trois instantanés rapprochés → écran fluide, pas plus de deux carillons en attente.
- [ ] **Étape 6 : doc** : section « Son » (ampli, broches, polarité relevée, carillons de chaque sorte, file) ; note d'essai mise à jour.
- [ ] **Étape 7 : commit** `feat: CrowPanel, carillons sur le haut-parleur`.

### Task 6 : rétroéclairage, mesure du débit, doc finale

**Fichiers :**
- Modifier : `displays/crowpanel-p4/firmware/main/main.cpp`
- Modifier : `docs/afficheurs/crowpanel-p4.md`, `ROADMAP.md`, `docs/essais/crowpanel-p4.md` si besoin

**Interfaces :**
- Consomme : `Screen::saver_on()` (tâche 2), `board::backlight(percent)` (tâche 4).
- Constantes : `kBacklightOn = 100`, `kBacklightSaver` (départ 15, réglé à l'œil) ; changement seulement quand `saver_on()` change.

- [ ] **Étape 1 : écrire** le suivi de l'économiseur dans la boucle.
- [ ] **Étape 2 : point d'arrêt carte** : laisser 5 min sans agent actif ni toucher → écran assombri et rétroéclairage bas ; un toucher → plein, rien ouvert dessous ; l'auteur juge le niveau bas.
- [ ] **Étape 3 : mesure** : relever dans le journal du serveur la taille des instantanés envoyés à la carte (onglet Afficheurs : « dernier instantané ») et chronométrer à l'écran l'appui sur Autoriser → `result` affiché, avec plusieurs agents actifs. Si le délai dépasse ~1 s de façon gênante pour l'auteur : baisser `max_bytes` de `crowpanel::hello` à 16 384 et remesurer. Écrire les chiffres dans la doc.
- [ ] **Étape 4 : doc finale** : `docs/afficheurs/crowpanel-p4.md` (rétroéclairage, débit mesuré, état « fait sur la carte ») ; `ROADMAP.md` : ligne S23 et cases de l'étape 5 (demandes sur la carte, son, démarrage, « Déconnecté », doc), « Terminé quand » de l'étape 5 si les quotas de test des deux fournisseurs (F34) sont visibles ensemble sur la carte, sinon le dire.
- [ ] **Étape 5 : vérifier** `./dev.sh test`, `./dev.sh test-common`, `./dev.sh e2e sim` verts.
- [ ] **Étape 6 : commit** `feat: CrowPanel, rétroéclairage de l'économiseur et doc de la carte`.
