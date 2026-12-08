# Bibliothèques embarquées

Copiées telles quelles depuis le registre npm, versions figées, servies par le serveur (`go:embed`) : aucun CDN, la page marche hors ligne.

| Fichier | Paquet npm | Version | Fichier d'origine | Licence |
| --- | --- | --- | --- | --- |
| `htmx-2.0.11.min.js` | `htmx.org` | 2.0.11 | `dist/htmx.min.js` | 0BSD (`LICENSE-htmx`) |
| `htmx-ext-sse-2.2.4.js` | `htmx-ext-sse` | 2.2.4 | `dist/sse.js` | 0BSD (`LICENSE-htmx-ext-sse`) |

Empreintes des archives (`dist.integrity` du registre, vérifiées au téléchargement le 8 décembre 2026) :

- `htmx.org-2.0.11.tgz` : `sha512-Thx/WtpeOQqSrqBCw/A1cwGJGg4UrVa3+sW0GmrM3p4gJgO89ecH4qtbnyzDDWFvBTqjnIMCgELTNt636dtamA==`
- `htmx-ext-sse-2.2.4.tgz` : `sha512-LJmxVhykyflBWgh5PvbRidcyuqMHlgfajmmzumvKctv9puvsufeH6OaejSMZTNTnEI8O2wXXn4ZZtBdpEMqmEQ==`

Mettre à jour : télécharger l'archive (`https://registry.npmjs.org/<paquet>/-/<paquet>-<version>.tgz`), comparer son sha512 en base64 (`openssl dgst -sha512 -binary <archive> | openssl base64 -A`) à `dist.integrity` de `https://registry.npmjs.org/<paquet>/<version>`, remplacer le fichier en changeant la version dans son nom, puis `page.html`, ce tableau et le test du paquet `web`.
