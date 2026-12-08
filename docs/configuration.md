# Configuration du serveur

Le serveur lit un fichier `config.json` facultatif au démarrage :

| Système | Fichier |
| --- | --- |
| macOS | `~/Library/Application Support/agent-beacon/config.json` (dossier du service) |
| ailleurs | `~/.config/agent-beacon/config.json` (`$XDG_CONFIG_HOME`) |

`agent-beacon -config <fichier>` en lit un autre (il doit alors exister).

## Règles

- Le fichier ne donne que les clés à changer ; les autres gardent leur valeur par défaut.
- Une **clé inconnue**, un mauvais type ou une **valeur hors bornes** est refusé : le serveur ne démarre pas et dit pourquoi. Un réglage mal écrit n'est jamais ignoré en silence.
- Le fichier est lu au démarrage : après une modification, `./dev.sh restart` (qui vérifie le fichier avant de relancer le service). `./dev.sh check` montre le fichier lu et les valeurs effectives.
- [`server/config.example.json`](../server/config.example.json) donne toutes les clés à leur valeur par défaut ; un test vérifie qu'il correspond au code et que chaque clé est décrite ici.

Exemple :

```json
{
  "logs": { "max_size_mb": 10 }
}
```

## Clés

### `logs` : journal du serveur

| Clé | Défaut | Bornes | Effet |
| --- | --- | --- | --- |
| `logs.max_size_mb` | `5` | 1 à 100 | Taille maximale du fichier de journal courant, en Mo. Au-delà, il devient `agent-beacon.log.1` et un nouveau fichier commence. |
| `logs.keep` | `3` | 1 à 20 | Nombre d'anciens fichiers gardés (`.1` à `.N`) ; le plus vieux est supprimé. |

Le journal occupe donc au plus (`keep` + 1) × `max_size_mb` Mo : 20 Mo par défaut. Voir [docs/serveur.md](serveur.md#journal).
