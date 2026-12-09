// host/pty_port.cpp — voir pty_port.h.
#include "pty_port.h"

#include <cerrno>
#include <cstdlib>
#include <cstring>
#include <fcntl.h>
#include <poll.h>
#include <sys/file.h>
#include <sys/stat.h>
#include <termios.h>
#include <unistd.h>

namespace beacon::host {

std::string default_sim_dir() {
  const char* home = std::getenv("AGENT_BEACON_HOME");
  if (home && home[0] == '/') return std::string(home) + "/cache/simulateurs";
  const char* user = std::getenv("HOME");
  std::string base = user ? user : "";
#ifdef __APPLE__
  base += "/Library/Caches";
#else
  const char* xdg = std::getenv("XDG_CACHE_HOME");
  if (xdg && xdg[0] == '/') {
    base = xdg;
  } else {
    base += "/.cache";
  }
#endif
  return base + "/agent-beacon/simulateurs";
}

namespace {

std::string errno_text() { return std::strerror(errno); }

// make_dirs : comme mkdir -p, dossiers créés en 0700.
bool make_dirs(const std::string& dir) {
  for (size_t i = 1; i <= dir.size(); ++i) {
    if (i < dir.size() && dir[i] != '/') continue;
    std::string part = dir.substr(0, i);
    if (::mkdir(part.c_str(), 0700) != 0 && errno != EEXIST) return false;
  }
  return true;
}

}  // namespace

bool PtyPort::open(const std::string& dir, const std::string& id, std::string& error) {
  close();
  if (!make_dirs(dir)) {
    error = "dossier " + dir + " : " + errno_text();
    return false;
  }
  file_ = dir + "/" + id + ".pty";
  lock_ = ::open(file_.c_str(), O_RDWR | O_CREAT | O_CLOEXEC, 0600);
  if (lock_ < 0) {
    error = file_ + " : " + errno_text();
    file_.clear();
    return false;
  }
  // Le serveur prend le verrou partagé quelques microsecondes toutes les
  // 10 s pour savoir si le simulateur vit : quelques essais avant de
  // conclure qu'un autre simulateur tient ce fichier.
  int locked = -1;
  for (int i = 0; i < 10 && locked != 0; ++i) {
    locked = ::flock(lock_, LOCK_EX | LOCK_NB);
    if (locked != 0 && errno != EWOULDBLOCK) break;
    if (locked != 0) ::usleep(20000);
  }
  if (locked != 0) {
    error = errno == EWOULDBLOCK ? "un simulateur « " + id + " » tourne déjà (" + file_ + ")"
                                 : file_ + " : verrou impossible : " + errno_text();
    ::close(lock_);
    lock_ = -1;
    file_.clear();  // pas à nous : surtout ne pas le retirer
    return false;
  }

  master_ = ::posix_openpt(O_RDWR | O_NOCTTY);
  if (master_ < 0 || ::grantpt(master_) != 0 || ::unlockpt(master_) != 0) {
    error = "pseudo-terminal : " + errno_text();
    close();
    return false;
  }
  const char* name = ::ptsname(master_);
  if (!name) {
    error = "pseudo-terminal sans nom : " + errno_text();
    close();
    return false;
  }
  slave_path_ = name;
  slave_ = ::open(name, O_RDWR | O_NOCTTY | O_CLOEXEC);
  termios t{};
  if (slave_ < 0 || ::tcgetattr(slave_, &t) != 0) {
    error = slave_path_ + " : " + errno_text();
    close();
    return false;
  }
  ::cfmakeraw(&t);
  if (::tcsetattr(slave_, TCSANOW, &t) != 0) {
    error = slave_path_ + " : mode brut : " + errno_text();
    close();
    return false;
  }
  ::fcntl(master_, F_SETFL, ::fcntl(master_, F_GETFL) | O_NONBLOCK);
  ::fcntl(master_, F_SETFD, FD_CLOEXEC);

  std::string content = slave_path_ + "\n";
  if (::ftruncate(lock_, 0) != 0 || ::pwrite(lock_, content.data(), content.size(), 0) != ssize_t(content.size())) {
    error = file_ + " : écriture : " + errno_text();
    close();
    return false;
  }
  return true;
}

void PtyPort::close() {
  if (lock_ >= 0) {
    // Retiré avant de lâcher le verrou : le serveur ne voit jamais le
    // fichier déverrouillé d'un simulateur qui s'en va.
    if (!file_.empty()) ::unlink(file_.c_str());
    ::close(lock_);
    lock_ = -1;
  }
  file_.clear();
  if (slave_ >= 0) ::close(slave_);
  if (master_ >= 0) ::close(master_);
  slave_ = master_ = -1;
  slave_path_.clear();
}

ssize_t PtyPort::read(char* buf, size_t n) {
  ssize_t got = ::read(master_, buf, n);
  if (got >= 0) return got;
  return (errno == EAGAIN || errno == EINTR) ? 0 : -1;
}

bool PtyPort::write(std::string_view data) {
  size_t done = 0;
  int waited = 0;
  while (done < data.size()) {
    ssize_t n = ::write(master_, data.data() + done, data.size() - done);
    if (n > 0) {
      done += size_t(n);
      continue;
    }
    if (n < 0 && errno != EAGAIN && errno != EINTR) return false;
    if (waited >= 1000) return false;
    pollfd p{master_, POLLOUT, 0};
    ::poll(&p, 1, 50);
    waited += 50;
  }
  return true;
}

void PtyPort::drop_unread() {
  if (slave_ >= 0) ::tcflush(slave_, TCIFLUSH);
}

}  // namespace beacon::host
