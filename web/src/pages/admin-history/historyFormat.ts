// DavyFlix: the duration formatter of upstream's Playback History rework,
// which Insights' title panel uses. The rest of that rework is not adopted.
import type { Translate } from "@/i18n";

export function formatHistoryDuration(seconds: number | null | undefined, t: Translate): string {
  if (seconds == null || !Number.isFinite(seconds) || seconds <= 0) {
    return t("web.admin.history.duration.none");
  }
  const rounded = Math.max(0, Math.floor(seconds));
  const hours = Math.floor(rounded / 3600);
  const minutes = Math.floor((rounded % 3600) / 60);
  const secs = rounded % 60;
  if (hours > 0) {
    return t("web.admin.history.duration.hoursMinutes", {
      hours: String(hours),
      minutes: String(minutes),
    });
  }
  if (minutes > 0) {
    return t("web.admin.history.duration.minutesSeconds", {
      minutes: String(minutes),
      seconds: String(secs),
    });
  }
  return t("web.admin.history.duration.seconds", { seconds: String(secs) });
}
