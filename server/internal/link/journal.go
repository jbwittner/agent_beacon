package link

import (
	"bytes"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Journal de la carte : ce qu'un afficheur écrit hors protocole (lignes
// « # … » de son firmware, journal de démarrage de la puce, texte d'un
// plantage) est recopié dans le journal du serveur, pour comprendre un
// redémarrage ou une panne sans moniteur série. Borné : une ligne est
// nettoyée (caractères de contrôle et séquences d'échappement retirés) et
// coupée à JournalMaxRunes, et au plus JournalMax lignes par
// JournalWindow ; le surplus est compté puis signalé d'une ligne.
const (
	JournalMax      = 60
	JournalWindow   = time.Minute
	JournalMaxRunes = 200
)

// journal : une ligne hors protocole reçue de la carte.
func (l *link) journal(line []byte) {
	text := journalText(line)
	if text == "" {
		return
	}
	now := l.m.now()
	if now.Sub(l.journalFrom) >= JournalWindow {
		if l.journalSkipped > 0 {
			l.m.logf("afficheur %s : carte : %d lignes de journal sautées", l.path, l.journalSkipped)
		}
		l.journalFrom, l.journalLines, l.journalSkipped = now, 0, 0
	}
	if l.journalLines >= JournalMax {
		l.journalSkipped++
		return
	}
	l.journalLines++
	l.m.logf("afficheur %s : carte : %s", l.path, text)
}

// journalText : la ligne sans fin de ligne ni préfixe « # » du firmware,
// séquences ANSI (couleurs du journal d'ESP-IDF) et caractères de contrôle
// retirés, octets invalides remplacés, coupée par « … ».
func journalText(line []byte) string {
	line = bytes.TrimRight(line, "\r\n")
	var b strings.Builder
	n := 0
	for i := 0; i < len(line); {
		c := line[i]
		if c == 0x1b { // ESC [ … lettre
			i++
			if i < len(line) && line[i] == '[' {
				i++
				for i < len(line) && (line[i] < 0x40 || line[i] > 0x7e) {
					i++
				}
				i++
			}
			continue
		}
		r, size := utf8.DecodeRune(line[i:])
		i += size
		if r == '\t' {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		if n == JournalMaxRunes {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	text := strings.TrimSpace(b.String())
	text = strings.TrimSpace(strings.TrimPrefix(text, "#"))
	return text
}
