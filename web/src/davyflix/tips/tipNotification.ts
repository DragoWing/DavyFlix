import type { AppNotification } from "@/api/types";

import { tipText } from "./tips";

/** The type of a tip's notification (internal/notifications/davyflix_tip.go). */
export const TIP_NOTIFICATION = "davyflix.tip";

/** "Heat" over "Tip van Davy: Deze moet je zien!". */
export function tipNotificationText(notification: AppNotification) {
  const { tip_from: from = "", tip_message: message } = notification.reason_flags ?? {};
  const line = tipText().from(from);
  return {
    title: notification.series_title || line,
    description: message ? `${line}: ${message}` : line,
  };
}
