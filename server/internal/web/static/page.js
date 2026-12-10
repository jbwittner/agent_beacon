// Page de suivi : htmx et son extension SSE remplacent les morceaux de la
// page par le HTML que le serveur pousse (voir page.html) et se
// reconnectent seuls. Ce script affiche l'état de la liaison, garde le
// curseur dans un champ de saisie pendant un remplacement, efface les
// messages de retour des actions après quelques secondes, décompte le délai
// des demandes, et trie et filtre les tableaux.
const liaison = document.getElementById("liaison");

function statut(texte, classe) {
  liaison.textContent = texte;
  liaison.className = "liaison " + classe;
}

document.body.addEventListener("htmx:sseMessage", () => statut("en direct", "ok"));
document.body.addEventListener("htmx:sseError", () => statut("serveur injoignable, nouvel essai…", "ko"));

// Le champ « message » d'une demande est gardé d'un rendu à l'autre
// (hx-preserve) ; le focus et la sélection sont remis s'ils s'y trouvaient.
let saisie = null;
document.body.addEventListener("htmx:sseBeforeMessage", () => {
  const el = document.activeElement;
  saisie = el && el.id && el.tagName === "INPUT"
    ? { id: el.id, debut: el.selectionStart, fin: el.selectionEnd }
    : null;
});
document.body.addEventListener("htmx:sseMessage", () => {
  if (!saisie) return;
  const el = document.getElementById(saisie.id);
  if (el && document.activeElement !== el) {
    el.focus();
    try { el.setSelectionRange(saisie.debut, saisie.fin); } catch (_) { /* type sans sélection */ }
  }
});

// Retour d'une action : effacé au bout de 8 s, sauf une erreur.
let effacement = null;
document.body.addEventListener("htmx:afterSwap", (ev) => {
  const zone = ev.target; // l'élément remplacé (les remplacements SSE n'ont pas de detail.target)
  if (!zone || zone.id !== "retour") return;
  clearTimeout(effacement);
  if (zone.querySelector(".retour.ok")) {
    effacement = setTimeout(() => { zone.textContent = ""; }, 8000);
  }
});

// Délai des demandes : décompté ici chaque seconde (data-fin, en ms Unix,
// donné par le serveur), sans renvoi du morceau par le serveur.
function decompte() {
  for (const td of document.querySelectorAll("td.delai[data-fin]")) {
    const reste = Math.max(0, Math.ceil((Number(td.dataset.fin) - Date.now()) / 1000));
    td.textContent = reste + " s";
  }
}
setInterval(decompte, 1000);

// Durées qui courent dans le détail d'une session (data-debut, en ms Unix,
// donné par le serveur) : comptées ici, comme display.ActionDuration, pour
// que le morceau ne change pas à chaque seconde (un morceau remplacé sous
// le pointeur perd le clic).
function duree(ms) {
  const d = Math.max(0, ms);
  if (d < 10000) {
    const dixiemes = Math.floor(d / 100);
    return Math.floor(dixiemes / 10) + "," + (dixiemes % 10) + " s";
  }
  const s = Math.floor(d / 1000);
  if (s < 60) return s + " s";
  if (s < 3600) return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
  const h = Math.floor(s / 3600);
  if (h < 24) return h + " h " + String(Math.floor(s / 60) % 60).padStart(2, "0");
  const j = Math.floor(h / 24);
  return h % 24 ? j + " j " + (h % 24) + " h" : j + " j";
}
function compte() {
  for (const el of document.querySelectorAll("[data-debut]")) {
    el.textContent = duree(Date.now() - Number(el.dataset.debut));
  }
}
setInterval(compte, 1000);
document.body.addEventListener("htmx:afterSwap", compte);
compte();

// Tri et filtre des tableaux (S18) : présentation seulement, dans la page.
// Un clic sur un en-tête « triable » trie la colonne (puis inverse) ; la clé
// est l'attribut data-tri de la cellule (date en ms, nombre) ou son texte.
// Le champ « Filtrer » cache les lignes qui ne contiennent pas tous les mots
// tapés (sans tenir compte des accents ni de la casse). Le choix de tri est
// gardé pour l'onglet (sessionStorage) et tout est réappliqué après chaque
// remplacement d'un morceau par le flux, qui arrive dans l'ordre du serveur.
const triCle = (nom) => "tri:" + nom;

function sansAccents(s) {
  return s.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
}

function lignes(tableau) {
  return tableau.tagName === "OL"
    ? Array.from(tableau.children)
    : Array.from(tableau.tBodies[0] ? tableau.tBodies[0].rows : []);
}

function cle(ligne, col) {
  const td = ligne.cells ? ligne.cells[col] : null;
  if (!td) return "";
  return td.dataset.tri !== undefined ? td.dataset.tri : td.textContent.trim();
}

function trier(tableau) {
  const etat = JSON.parse(sessionStorage.getItem(triCle(tableau.dataset.tableau)) || "null");
  const ths = tableau.tHead ? Array.from(tableau.tHead.rows[0].cells) : [];
  ths.forEach((th, i) => {
    th.classList.toggle("tri-haut", !!etat && etat.col === i && etat.sens > 0);
    th.classList.toggle("tri-bas", !!etat && etat.col === i && etat.sens < 0);
    if (th.classList.contains("triable")) {
      th.setAttribute("aria-sort", etat && etat.col === i ? (etat.sens > 0 ? "ascending" : "descending") : "none");
    }
  });
  const corps = tableau.tBodies[0];
  const rangs = lignes(tableau);
  rangs.forEach((r, i) => { if (r.dataset.rang === undefined) r.dataset.rang = i; }); // ordre du serveur
  if (!etat) {
    rangs.sort((a, b) => a.dataset.rang - b.dataset.rang);
    for (const r of rangs) corps.appendChild(r);
    return;
  }
  const coll = new Intl.Collator("fr", { numeric: true, sensitivity: "base" });
  rangs.sort((a, b) => {
    const x = cle(a, etat.col), y = cle(b, etat.col);
    const nx = Number(x), ny = Number(y);
    const r = x !== "" && y !== "" && !isNaN(nx) && !isNaN(ny) ? nx - ny : coll.compare(x, y);
    return r * etat.sens;
  });
  for (const r of rangs) corps.appendChild(r);
}

function filtrer(nom) {
  const champ = document.querySelector('input.filtre[data-filtre="' + nom + '"]');
  const tableau = document.querySelector('[data-tableau="' + nom + '"]');
  const compte = document.querySelector('[data-compte="' + nom + '"]');
  if (!champ || !tableau) return;
  const mots = sansAccents(champ.value).split(/\s+/).filter(Boolean);
  const rangs = lignes(tableau);
  let vus = 0;
  for (const r of rangs) {
    const texte = sansAccents(r.textContent);
    const garde = mots.every((m) => texte.includes(m));
    r.hidden = !garde;
    if (garde) vus++;
  }
  if (compte) compte.textContent = mots.length ? vus + " / " + rangs.length : "";
}

function appliquer() {
  for (const t of document.querySelectorAll("table[data-tableau]")) trier(t);
  for (const t of document.querySelectorAll("[data-tableau]")) filtrer(t.dataset.tableau);
}

document.body.addEventListener("click", (ev) => {
  const th = ev.target.closest("th.triable");
  if (!th) return;
  const tableau = th.closest("table[data-tableau]");
  const col = Array.from(th.parentNode.cells).indexOf(th);
  const nom = triCle(tableau.dataset.tableau);
  const avant = JSON.parse(sessionStorage.getItem(nom) || "null");
  // Premier clic : croissant (dates : la plus ancienne d'abord), puis
  // décroissant, puis retour à l'ordre du serveur.
  let etat = { col, sens: 1 };
  if (avant && avant.col === col) etat = avant.sens > 0 ? { col, sens: -1 } : null;
  if (etat) sessionStorage.setItem(nom, JSON.stringify(etat));
  else sessionStorage.removeItem(nom);
  trier(tableau);
});

// Texte de chaque filtre, remis dans le champ après un remplacement (avant
// que le focus ne soit rendu, à htmx:sseMessage).
const filtres = {};
document.body.addEventListener("input", (ev) => {
  if (!ev.target.matches("input.filtre")) return;
  filtres[ev.target.dataset.filtre] = ev.target.value;
  filtrer(ev.target.dataset.filtre);
});

function remettreFiltres() {
  for (const champ of document.querySelectorAll("input.filtre")) {
    const v = filtres[champ.dataset.filtre];
    if (v !== undefined && champ.value !== v) champ.value = v;
  }
}

document.body.addEventListener("htmx:afterSwap", () => { remettreFiltres(); appliquer(); });
document.body.addEventListener("htmx:sseMessage", appliquer);
appliquer();

// Onglet Afficheurs (S19) : le morceau arrive par le flux (états, tailles,
// aperçus) mais n'est pas remplacé tant qu'une fiche est modifiée : un nom
// ou une case qui diffère de ce que le serveur a rendu (defaultValue,
// defaultChecked ; revenir à la valeur rendue lève la suspension). La saisie
// et la version d'afficheurs.json qu'elle suppose restent ensemble ; un
// bandeau (#afficheurs-suspendu) dit que la mise à jour est suspendue.
// Une action sur une carte (Enregistrer, Libérer, Reprendre, Oublier) qui
// aboutit, ou répond 404 (fiche disparue) ou 409 (fichier changé), rend ses
// valeurs « de référence » : la carte est remplacée au rendu suivant (15 s
// au plus). Tout est relu dans la page : une fiche disparue ne bloque plus
// rien. Les aperçus ouverts restent ouverts d'un rendu à l'autre.
const suspendu = document.getElementById("afficheurs-suspendu");

function ficheModifiee(f) {
  for (const el of f.elements) {
    if (el.type === "checkbox" && !el.disabled && el.checked !== el.defaultChecked) return true;
    if (el.type === "text" && el.value !== el.defaultValue) return true;
  }
  return false;
}

function ficheEnCours() {
  return Array.from(document.querySelectorAll("form.fiche")).some(ficheModifiee);
}

function majSuspendu() {
  if (suspendu) suspendu.hidden = !ficheEnCours();
}

// accepter : les valeurs de la fiche deviennent celles de référence.
function accepter(f) {
  for (const el of f.elements) {
    if (el.type === "checkbox") el.defaultChecked = el.checked;
    else if (el.type === "text") el.defaultValue = el.value;
  }
}

document.body.addEventListener("htmx:sseBeforeMessage", (ev) => {
  if (ev.target.id === "afficheurs" && ficheEnCours()) ev.preventDefault();
  majSuspendu();
});
for (const type of ["input", "change"]) {
  document.body.addEventListener(type, (ev) => {
    if (ev.target.closest && ev.target.closest("form.fiche")) majSuspendu();
  });
}
document.body.addEventListener("htmx:afterRequest", (ev) => {
  const carte = ev.detail.elt && ev.detail.elt.closest && ev.detail.elt.closest("article.fiche");
  const code = ev.detail.xhr ? ev.detail.xhr.status : 0;
  if (carte && (ev.detail.successful || code === 404 || code === 409)) {
    const f = carte.querySelector("form.fiche");
    if (f) accepter(f);
  }
  majSuspendu();
});
document.body.addEventListener("htmx:afterSwap", majSuspendu);
const apercus = new Set();
document.addEventListener("toggle", (ev) => {
  const d = ev.target;
  if (!d.matches || !d.matches("details.apercu") || !d.id) return;
  if (d.open) apercus.add(d.id); else apercus.delete(d.id);
}, true);
document.body.addEventListener("htmx:sseMessage", () => {
  for (const id of apercus) {
    const d = document.getElementById(id);
    if (d && !d.open) d.open = true;
  }
});
