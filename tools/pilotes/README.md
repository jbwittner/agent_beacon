# Pilotes côté Mac

Copies gardées de côté des pilotes nécessaires pour parler aux afficheurs. Rien ne les installe automatiquement : l'auteur les installe lui-même.

## CH34xVCPDriver.dmg — pont USB-série WCH (CrowPanel 10.1")

Le port USB du CrowPanel Advanced 10.1" (ESP32-P4) passe par un pont USB-série **WCH CH340K** (VID `0x1A86`, PID `0x7522`). macOS ne le reconnaît pas sans ce pilote : la carte est vue sur le bus USB, mais aucun `/dev/cu.*` n'apparaît. Avec le pilote, le port apparaît en `/dev/cu.wchusbserial…`.

| | |
| --- | --- |
| Source | dépôt officiel de WCH : <https://github.com/WCHSoftGroup/ch34xser_macos> (fichier `CH34xVCPDriver.dmg`, commit `239e676` « V2.1 Release » du 11 septembre 2026) ; page de téléchargement du fabricant : <http://www.wch.cn/downloads/CH341SER_MAC_ZIP.html> |
| Version | 2.1 (`cn.wch.CH34xVCPDriver`) |
| SHA-256 | `8fbaa392ab06a1f942f996ec12ab1bf9c5567755ebad3c9db591641aa9b787b8` |
| Blob git | `280ccbee87645ba1c4ffee2ac6fa3c88a03b75b7`, identique à celui du dépôt WCH |
| Signature | Developer ID Application: Nanjing Qinheng Microelectronics Co., Ltd. (`5JZGQTGU4W`), notarisée par Apple |

Vérifier la copie :

```bash
shasum -a 256 tools/pilotes/CH34xVCPDriver.dmg
```

```bash
gh api repos/WCHSoftGroup/ch34xser_macos/contents/CH34xVCPDriver.dmg --jq .sha
```

```bash
git hash-object tools/pilotes/CH34xVCPDriver.dmg
```

Les deux dernières commandes doivent afficher la même valeur.

Installation (Mac Apple Silicon, macOS 11 et plus : le `.dmg`, pas le `.pkg`) :

1. Ouvrir le `.dmg`, glisser « CH34xVCPDriver » dans Applications.
2. Lancer l'app, cliquer sur **Install**.
3. Autoriser l'extension dans Réglages Système → Général → Éléments de connexion et extensions → Extensions de pilote.
4. Débrancher, rebrancher la carte : `ls /dev/cu.wchusbserial*`.

Désinstallation : mettre l'app à la corbeille, redémarrer avant de réinstaller.
