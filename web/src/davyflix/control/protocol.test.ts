import { describe, expect, it } from "vitest";

import { correctDrift, planRooms, playingNow, type RemoteDevice } from "./protocol";

const device = (id: string, extra: Partial<RemoteDevice> = {}): RemoteDevice => ({
  id,
  name: id,
  platform: "android_tv",
  leader: false,
  paused: false,
  position: 0,
  session_id: `s-${id}`,
  ...extra,
});

describe("DavyFlix Control", () => {
  it("adds screens before it lets others go, and moves to a single one", () => {
    const phone = device("phone");
    expect(planRooms(phone, ["phone"], ["tv"])).toEqual([{ action: "move", target_ids: ["tv"] }]);
    expect(planRooms(phone, ["phone"], ["phone", "tv", "bed"])).toEqual([
      { action: "add", target_ids: ["tv", "bed"] },
    ]);
    expect(planRooms(phone, ["phone", "tv"], ["tv"])).toEqual([
      { action: "remove", target_ids: ["phone"] },
    ]);
    expect(planRooms(phone, ["phone"], ["tv", "bed"])).toEqual([
      { action: "add", target_ids: ["tv", "bed"] },
      { action: "remove", target_ids: ["phone"] },
    ]);
    expect(planRooms(phone, ["phone"], [])).toEqual([{ action: "stop_all" }]);
  });

  it("lists a group once, by its leader", () => {
    const devices = [
      device("a", { group_id: "g" }),
      device("b", { group_id: "g", leader: true }),
      device("c"),
      device("idle", { session_id: undefined }),
    ];
    expect(playingNow(devices).map((d) => d.id)).toEqual(["b", "c"]);
  });

  it("nudges small drift and seeks large drift", () => {
    expect(correctDrift(0.03)).toEqual({ kind: "none" });
    expect(correctDrift(0.5)).toEqual({ kind: "rate", rate: 1.05 });
    expect(correctDrift(-0.1)).toEqual({ kind: "rate", rate: 0.98 });
    expect(correctDrift(9)).toEqual({ kind: "seek" });
  });
});
