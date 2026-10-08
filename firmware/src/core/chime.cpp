#include "core/chime.h"

namespace beacon {

Chime chime_for(NoticeKind kind) {
  Chime chime;
  switch (kind) {
    case NoticeKind::Permission:
      chime.count = 2;
      chime.onMs[0] = 80;
      chime.onMs[1] = 80;
      break;
    case NoticeKind::Question:
      chime.count = 1;
      chime.onMs[0] = 80;
      break;
    case NoticeKind::Failed:
      chime.count = 1;
      chime.onMs[0] = 400;
      break;
    case NoticeKind::Done:
      chime.count = 1;
      chime.onMs[0] = 40;
      break;
  }
  return chime;
}

}  // namespace beacon
