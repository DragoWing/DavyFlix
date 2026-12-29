import { useEffect, useRef, useState, type PointerEvent } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

const VIEW = 288;
const OUTPUT = 512;
const MAX_ZOOM = 8;

interface Frame {
  /** Centre of the circle, as a fraction of the picture. */
  x: number;
  y: number;
  zoom: number;
}

/** The part of the picture inside the circle: at zoom 1 its short side fits. */
function cropBox(image: ImageBitmap, { x, y, zoom }: Frame) {
  const side = Math.min(image.width, image.height) / zoom;
  const clamp = (center: number, size: number) =>
    Math.min(Math.max(center * size - side / 2, 0), size - side);
  return { left: clamp(x, image.width), top: clamp(y, image.height), side };
}

function paint(canvas: HTMLCanvasElement, image: ImageBitmap, frame: Frame) {
  const context = canvas.getContext("2d");
  if (!context) return;
  const { left, top, side } = cropBox(image, frame);
  context.imageSmoothingQuality = "high";
  context.drawImage(image, left, top, side, side, 0, 0, canvas.width, canvas.height);
}

/** DavyFlix fork: drag and zoom a picture until the face fills the circle. */
export function CropDialog({
  image,
  dutch,
  busy,
  onCancel,
  onSave,
}: {
  image: ImageBitmap;
  dutch: boolean;
  busy: boolean;
  onCancel: () => void;
  onSave: (file: File) => void;
}) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const drag = useRef<{ x: number; y: number } | null>(null);
  const [frame, setFrame] = useState<Frame>({ x: 0.5, y: 0.35, zoom: 1.5 });

  useEffect(() => {
    if (canvas.current) paint(canvas.current, image, frame);
  }, [image, frame]);

  function move(dx: number, dy: number) {
    setFrame((current) => {
      const { left, top, side } = cropBox(image, current);
      // From the clamped position, so a drag past the edge does not pile up.
      return {
        ...current,
        x: (left + side / 2 - (dx * side) / VIEW) / image.width,
        y: (top + side / 2 - (dy * side) / VIEW) / image.height,
      };
    });
  }

  function onPointerMove(event: PointerEvent) {
    if (!drag.current) return;
    move(event.clientX - drag.current.x, event.clientY - drag.current.y);
    drag.current = { x: event.clientX, y: event.clientY };
  }

  function save() {
    const output = document.createElement("canvas");
    output.width = output.height = OUTPUT;
    paint(output, image, frame);
    output.toBlob(
      (blob) => {
        if (blob) onSave(new File([blob], "avatar.jpg", { type: "image/jpeg" }));
      },
      "image/jpeg",
      0.92,
    );
  }

  return (
    <Dialog open onOpenChange={(open) => (open ? null : onCancel())}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>{dutch ? "Kies wie je wilt zijn" : "Choose who you want to be"}</DialogTitle>
          <DialogDescription>
            {dutch
              ? "Sleep het beeld en zoom in tot het gezicht de cirkel vult."
              : "Drag the picture and zoom in until the face fills the circle."}
          </DialogDescription>
        </DialogHeader>
        <canvas
          ref={canvas}
          width={VIEW * 2}
          height={VIEW * 2}
          tabIndex={0}
          role="img"
          aria-label={
            dutch ? "Uitsnede; verplaats met de pijltjes" : "Crop; move it with the arrow keys"
          }
          style={{ width: VIEW, height: VIEW }}
          className="border-border focus-visible:ring-ring mx-auto cursor-grab touch-none rounded-full border outline-none focus-visible:ring-2 active:cursor-grabbing"
          onPointerDown={(event) => {
            event.currentTarget.setPointerCapture(event.pointerId);
            drag.current = { x: event.clientX, y: event.clientY };
          }}
          onPointerMove={onPointerMove}
          onPointerUp={() => (drag.current = null)}
          onPointerCancel={() => (drag.current = null)}
          onKeyDown={(event) => {
            const step =
              { ArrowLeft: [12, 0], ArrowRight: [-12, 0], ArrowUp: [0, 12] }[event.key] ??
              (event.key === "ArrowDown" ? [0, -12] : null);
            if (!step) return;
            event.preventDefault();
            move(step[0] ?? 0, step[1] ?? 0);
          }}
        />
        <input
          type="range"
          min={1}
          max={MAX_ZOOM}
          step={0.05}
          value={frame.zoom}
          aria-label={dutch ? "Inzoomen" : "Zoom"}
          className="accent-primary w-full"
          onChange={(event) => setFrame({ ...frame, zoom: Number(event.target.value) })}
        />
        <DialogFooter>
          <Button variant="outline" onClick={onCancel}>
            {dutch ? "Annuleren" : "Cancel"}
          </Button>
          <Button disabled={busy} onClick={save}>
            {dutch ? "Als avatar gebruiken" : "Use as avatar"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
