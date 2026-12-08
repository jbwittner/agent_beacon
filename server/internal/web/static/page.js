// Page de suivi : htmx et son extension SSE remplacent la zone d'état par
// le HTML que le serveur pousse (événement « etat », voir page.html) et se
// reconnectent seuls. Ce script ne fait qu'afficher l'état de la liaison.
const liaison = document.getElementById("liaison");

function statut(texte, classe) {
  liaison.textContent = texte;
  liaison.className = "liaison " + classe;
}

document.body.addEventListener("htmx:sseMessage", () => statut("en direct", "ok"));
document.body.addEventListener("htmx:sseError", () => statut("serveur injoignable, nouvel essai…", "ko"));
