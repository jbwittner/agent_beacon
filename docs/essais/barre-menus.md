# Essai : icône de barre des menus en Go, lancée par un LaunchAgent

8 décembre 2026 · session S2 de la [feuille de route](../../ROADMAP.md)

## Verdict

**Faisable avec `fyne.io/systray`, sans Xcode.** Lancée par un LaunchAgent (domaine `gui/<uid>`, `ProcessType` `Background` comme beacon-host), l'icône s'affiche, suit le thème clair / sombre, montre un compteur à côté de l'icône, et le menu répond (Ouvrir, Pause cochable, Quitter). Les mises à jour viennent de n'importe quelle goroutine. Coût : ~17 Mo de mémoire en plus (AppKit), 0 % de CPU au repos.

**Recommandé pour S17 : l'icône dans un binaire à part, `beacon-menubar`, lancé et surveillé par le serveur**, client de la même API locale que la page web. Le serveur reste en Go pur (`CGO_ENABLED=0`), un plantage d'AppKit ne l'emporte pas, et l'icône peut ne pas démarrer du tout (pas de session graphique, désactivée dans la config). Un processus enfant d'un programme lancé par launchd affiche son icône normalement (vérifié).

| Critère | Résultat |
| --- | --- |
| Compilation | cgo obligatoire ; les Command Line Tools suffisent (pas d'Xcode) ; `CGO_ENABLED=0` ne compile pas le paquet |
| Icône sous LaunchAgent | oui, en `ProcessType` `Background`, aucune icône dans le Dock, binaire hors `.app` |
| Processus enfant du service | oui, icône et menu identiques |
| Compteur | titre texte à droite de l'icône (`SetTitle`), mis à jour instantanément |
| Thème clair / sombre | icône gabarit (noir sur transparent) teintée par macOS ; icône colorée possible pour l'alerte (non gabarit) |
| Menu | entrées grisées pour l'état, case à cocher, séparateurs ; libellés modifiables à chaud |
| Quitter | `Run` rend la main, code de sortie 0 → launchd ne relance pas (`KeepAlive` / `SuccessfulExit` = `false`) |
| Plantage (`kill -9`) | relancé par launchd en ~3 s |
| Arrêt du service (`launchctl bootout`, SIGTERM) | `systray.Quit()` depuis le gestionnaire de signal : sortie propre |
| Mémoire | 22 Mo d'empreinte physique avec l'icône, 4,7 Mo pour le même programme sans icône |
| CPU au repos | 0,0 % |

Versions : macOS 27.0.1, Go 1.27.1, `fyne.io/systray` v1.12.2, Command Line Tools (sans Xcode).

## Montage de l'essai

Code jetable, non versionné : un programme Go qui ouvre un petit serveur HTTP en boucle locale (`POST /count?n=3`, `POST /alert?on=1` pour simuler demandes en attente et alerte de quota) et l'icône avec le menu prévu par la conception (« 3 demandes en attente », « Afficheur : déconnecté », Ouvrir le tableau de bord, Pause, Quitter). Binaire copié dans `~/Library/Application Support/…` (chemin avec espace, comme beacon-host), plist sous un label d'essai distinct, puis retirés. Les clics et l'aspect ont été vérifiés à l'œil par l'auteur, les événements dans le journal du programme.

```mermaid
flowchart LR
    L["launchd<br/>(gui/uid)"] --> S["serveur<br/>Go pur"]
    S -->|lance, relance si plantage| M["beacon-menubar<br/>cgo + AppKit"]
    M -->|API locale + jeton<br/>état, Pause, Quitter| S
    M -->|open URL| N["navigateur<br/>tableau de bord"]
```

*Organisation recommandée pour S17 (l'essai, lui, tenait en un seul processus, puis en enfant d'un shell lancé par launchd).*

## Constats

### Compilation

- `fyne.io/systray` sur macOS = Objective-C via cgo, lié à Cocoa / AppKit. Compile avec les seuls Command Line Tools (`xcode-select -p` → `/Library/Developer/CommandLineTools`), en ~3 s à froid.
- Avec `CGO_ENABLED=0`, le paquet ne compile pas (`undefined: nativeLoop`…) : pas de repli automatique. Dans un seul binaire, il faudrait une étiquette de compilation pour avoir un serveur sans icône (Linux plus tard, compilation croisée).
- Dépendances ajoutées : `godbus/dbus` (Linux seulement) et `golang.org/x/sys`.

### Sous launchd

- Domaine `gui/<uid>` (`launchctl bootstrap gui/$(id -u)`), `ProcessType` `Background` : l'icône apparaît en ~0,2 s après le lancement, le menu réagit sans délai perceptible. Pas besoin de passer en `Interactive`.
- Le binaire n'est pas dans un `.app` et la bibliothèque ne règle pas la politique d'activation : macOS le traite en processus d'arrière-plan (`lsappinfo` : `background only`), donc **pas d'icône dans le Dock**, rien à faire.
- `RunAtLoad` dans le domaine graphique = lancement à l'ouverture de session, même mécanisme que beacon-host (non revérifié par une déconnexion).
- Le même programme chargé dans le domaine `user/<uid>` avec `LimitLoadToSessionType` `Background` a **quand même** affiché son icône : session ouverte, le WindowServer reste joignable. Le vrai cas sans écran (avant l'ouverture de session, SSH) n'a pas pu être reproduit.

### Fil d'exécution et arrêt

- La bibliothèque verrouille la goroutine principale sur le fil principal (`runtime.LockOSThread` dans son `init`) ; `systray.Run` bloque `main`. Tout le reste (serveur HTTP, sources) vit dans des goroutines. Les appels `SetTitle`, `SetIcon` et `MenuItem.SetTitle` depuis une goroutine sont renvoyés au fil principal par la bibliothèque : aucune précaution côté Go.
- Clics reçus sur des canaux (`ClickedCh`) ; une case à cocher se coche à la main (`Check` / `Uncheck`).
- `systray.Quit()` arrête la boucle AppKit (`[NSApp stop:]`) et **`Run` rend la main** ; le rappel `onExit` passé à `Run` n'est **pas** appelé dans ce cas (seulement sur `applicationWillTerminate`). L'arrêt propre du programme se fait donc après le retour de `Run`, pas dans `onExit`.

### Icône et menu

- Icône gabarit 44×44 px (22 pt en @2x), noire sur fond transparent : macOS la teinte comme les autres icônes, en clair et en sombre.
- Alerte : icône colorée non gabarit (disque orange) passée par `SetIcon`, retour au gabarit par `SetTemplateIcon` ; la bascule est instantanée.
- Compteur : `SetTitle("3")` affiche le texte à droite de l'icône ; `""` le retire. Lisible et peu large, mieux qu'un nombre dessiné dans l'icône.
- « Ouvrir le tableau de bord » : `open http://127.0.0.1:…` ouvre le navigateur par défaut.

### Coût

- Empreinte physique (`footprint`) : 22 Mo avec l'icône, 4,7 Mo pour le même programme lancé avec `-noicon`. beacon-host aujourd'hui : 22 Mo. Avec l'icône, le total visé (« ~20 Mo ») devient ~40 Mo, que l'icône soit dans le serveur ou à part.
- CPU : 0,0 % au repos, 0,5 s de temps CPU cumulé pour le démarrage et quelques mises à jour.
- Binaire d'essai : 8,8 Mo.

## Conséquences pour la barre des menus (S17)

Deux organisations possibles :

| | Icône dans le serveur | Binaire `beacon-menubar` enfant du serveur (recommandé) |
| --- | --- | --- |
| Compilation du serveur | cgo obligatoire, ou étiquette de compilation | Go pur, `CGO_ENABLED=0`, comme les tests |
| Plantage côté AppKit | emporte le serveur (et les demandes en attente) | le serveur relance l'icône, rien perdu |
| Pas de session graphique | risque d'arrêt au démarrage d'AppKit, à détecter avant | l'icône ne démarre pas ou s'arrête, le serveur continue |
| Accès à l'état | direct | même API locale que la page (état en SSE, Pause, Quitter), jeton lu dans le fichier du serveur comme `beacon-hook` |
| Fils d'exécution | `main` réservé à AppKit, le serveur en goroutines | aucune contrainte dans le serveur |
| Binaires à installer | un | trois (serveur, `beacon-hook`, `beacon-menubar`), un seul LaunchAgent |

Pour la version recommandée :

- Le serveur lance `beacon-menubar` si la config le demande (activé par défaut sur macOS), le relance avec un délai croissant s'il s'arrête sur erreur, et l'arrête en s'arrêtant.
- « Quitter » dans le menu demande au serveur de s'arrêter (action à jeton) ; le serveur sort avec le code 0, launchd ne le relance pas.
- « Pause » = même action que sur la page ; l'état coché vient du serveur, pas du clic.
- Le serveur reste entièrement utilisable sans l'icône (risque déjà accepté dans la conception).

## Non testé

- Lancement à l'ouverture de session après redémarrage (mécanisme identique à beacon-host).
- Démarrage sans aucune session graphique (avant connexion, SSH) : comportement d'AppKit inconnu, d'où l'icône dans un processus à part.
- Icône masquée par l'encoche quand la barre des menus est pleine : macOS ne prévient pas ; la page web reste l'interface complète.
- Notifications système (`UNUserNotificationCenter`) : demandent un `.app` signé, hors périmètre (l'alerte passe par l'icône et les afficheurs).
