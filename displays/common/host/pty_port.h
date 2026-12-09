// host/pty_port.h — port série simulé, pour les simulateurs sur le Mac (et
// Linux) : jamais compilé pour une carte.
//
// Le simulateur tient le côté maître d'un pseudo-terminal ; le serveur ouvre
// le côté esclave (/dev/ttysNNN) comme le port d'une carte branchée. Pour
// qu'il le trouve, le simulateur écrit le chemin de l'esclave dans
// <dossier>/<id>.pty (dossier « simulateurs » du cache du serveur) et garde
// ce fichier verrouillé (flock exclusif) tant qu'il tourne : le serveur
// n'ouvre que le pty d'un fichier verrouillé, jamais celui d'un simulateur
// arrêté (le numéro du pty a pu passer à un vrai terminal). Le fichier est
// retiré à la fermeture.
//
// Le simulateur garde aussi l'esclave ouvert, en mode brut : sans cela, le
// terminal ferait l'écho de ce qu'il écrit, et le côté maître recevrait une
// erreur à chaque fermeture du port par le serveur.
#pragma once

#include <string>
#include <string_view>
#include <sys/types.h>

namespace beacon::host {

// default_sim_dir : dossier des simulateurs du serveur, celui qu'il relit
// toutes les 10 s : $AGENT_BEACON_HOME/cache/simulateurs, sinon
// ~/Library/Caches/agent-beacon/simulateurs (macOS) ou
// ${XDG_CACHE_HOME:-~/.cache}/agent-beacon/simulateurs.
std::string default_sim_dir();

class PtyPort {
 public:
  PtyPort() = default;
  PtyPort(const PtyPort&) = delete;
  PtyPort& operator=(const PtyPort&) = delete;
  ~PtyPort() { close(); }

  // open : crée le pty et <dir>/<id>.pty (dir créé au besoin, 0700). Faux
  // avec error en français : pty impossible, dossier ou fichier impossible,
  // simulateur du même id déjà lancé.
  bool open(const std::string& dir, const std::string& id, std::string& error);
  void close();

  int fd() const { return master_; }  // à surveiller en lecture (poll)
  const std::string& path() const { return slave_path_; }
  const std::string& file() const { return file_; }

  // read : octets reçus du serveur ; 0 : rien pour l'instant ; -1 : erreur.
  ssize_t read(char* buf, size_t n);
  // write : écrit la ligne en entier (attend au plus 1 s que le tampon se
  // vide) ; faux si elle n'a pas pu partir entière.
  bool write(std::string_view data);
  // drop_unread : jette ce que le serveur n'a pas lu (des hello qui
  // s'empileraient tant qu'il n'a pas ouvert le port).
  void drop_unread();

 private:
  int master_ = -1;
  int slave_ = -1;
  int lock_ = -1;
  std::string slave_path_;
  std::string file_;
};

}  // namespace beacon::host
