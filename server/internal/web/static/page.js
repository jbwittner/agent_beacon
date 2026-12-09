// Page de suivi : htmx et son extension SSE remplacent les morceaux de la
// page par le HTML que le serveur pousse (voir page.html) et se
// reconnectent seuls. Ce script affiche l'état de la liaison, garde le
// curseur dans un champ de saisie pendant un remplacement, efface les
// messages de retour des actions après quelques secondes et décompte le
// délai des demandes.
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
