// DavyFlix: draws the built-in profile avatars and writes them as PNG files to
// web/public/profile-avatars/. The Android apps cannot draw SVG avatars, so the
// server only offers these pictures.
//
// Run from the repository root (needs Playwright with Chromium), then shrink the
// files to 256 colors (needs pip install pillow):
//   node web/scripts/generate-davyflix-avatars.mjs
//   python3 -c "import glob; from PIL import Image
//   for f in glob.glob('web/public/profile-avatars/*.png'):
//       im = Image.open(f)
//       im = im.convert('RGB').quantize(256) if 'farm' in f else im.quantize(256)
//       im.save(f, optimize=True)"
//
// The names must match internal/profileavatar/davyflix_presets.go and
// web/src/davyflix/avatars/presets.ts.
import { createRequire } from "node:module";
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const { chromium } = createRequire(import.meta.url)("playwright");
const publicDir = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "../public/profile-avatars",
);
const outDir = process.argv[2] ?? publicDir;

const INK = "#1b1b2b";
const circle = (x, y, r, fill, extra = "") =>
  `<circle cx="${x}" cy="${y}" r="${r}" fill="${fill}" ${extra}/>`;
const oval = (x, y, rx, ry, fill, extra = "") =>
  `<ellipse cx="${x}" cy="${y}" rx="${rx}" ry="${ry}" fill="${fill}" ${extra}/>`;
const shape = (d, fill, extra = "") => `<path d="${d}" fill="${fill}" ${extra}/>`;
const line = (d, color = INK, width = 6) =>
  `<path d="${d}" fill="none" stroke="${color}" stroke-width="${width}" stroke-linecap="round" stroke-linejoin="round"/>`;
const rect = (x, y, w, h, r, fill, extra = "") =>
  `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${r}" fill="${fill}" ${extra}/>`;
/** Draws a part on the left and its mirror image on the right. */
const both = (part) => part + `<g transform="matrix(-1 0 0 1 256 0)">${part}</g>`;
const eyes = (x = 100, y = 130, r = 10) =>
  both(circle(x, y, r, INK)) +
  circle(x + 3, y - 4, r / 3, "#fff") +
  circle(259 - x, y - 4, r / 3, "#fff");
const cheeks = (x = 82, y = 156, fill = "#ff7d8e") =>
  both(oval(x, y, 12, 8, fill, 'opacity=".55"'));
const smile = (y = 160, w = 14) => line(`M${128 - w} ${y}q${w} ${w} ${w * 2} 0`);
const muzzle = (y = 152) => line(`M128 ${y}v8m-14 2q7 9 14 0q7 9 14 0`, INK, 5);
const nose = (y = 146, fill = INK) =>
  shape(`M116 ${y - 6}h24q2 0 1 3l-10 10q-3 3-6 0l-10-10q-1-3 1-3z`, fill);

// name: [background from, background to, drawing]
const AVATARS = {
  // Films and series: original characters per genre, never a copy of an existing one.
  vampire: [
    "#ef4444",
    "#450a0a",
    shape("M34 236V290H222V236Q216 150 172 176H84Q40 150 34 236z", "#111827") +
      both(shape("M66 128l-22-22q0 34 18 44z", "#e7e5f4")) +
      circle(128, 138, 70, "#e7e5f4") +
      shape(
        "M58 138C50 60 92 50 128 52s78 8 70 86q-16-12-22-38-30 0-48 24-18-24-48-24-6 26-22 38z",
        "#111827",
      ) +
      both(line("M86 118l26 8", INK, 6)) +
      eyes(102, 142, 10) +
      line("M100 172q28 12 56 0", INK, 6) +
      both(shape("M106 175l14 2-7 17z", "#fff")),
  ],
  zombie: [
    "#a5b4fc",
    "#3730a3",
    circle(128, 142, 74, "#a3c585") +
      shape(
        "M56 128C50 62 96 50 132 54q58 2 70 74l-18-20-12 14-16-24-14 20-16-22-16 24-18-18-10 22z",
        "#3f3f46",
      ) +
      circle(96, 140, 20, "#fff") +
      circle(96, 140, 6, INK) +
      circle(160, 142, 14, "#fef08a") +
      circle(160, 142, 5, INK) +
      line("M94 182q36-14 70 2", INK, 6) +
      line("M108 172v14M128 170v14M148 172v14", INK, 4) +
      line("M168 166l24 12M176 162l-4 18M186 166l-4 18", "#4d6b35", 4),
  ],
  mummy: [
    "#fbbf24",
    "#92400e",
    circle(128, 138, 80, "#f5ecd7") +
      rect(58, 116, 140, 40, 16, "#292524") +
      both(circle(100, 136, 11, "#fde047") + circle(100, 136, 5, INK)) +
      line(
        "M62 92q60 22 122-10M72 78q50 10 90-12M54 164q70 24 150-6M62 186q60 14 128-10M84 204q50 6 88-10M52 108q70 14 150-8",
        "#c9b48a",
        5,
      ) +
      shape("M182 178q40 8 34 46l-14-8q-2-20-28-24z", "#f5ecd7"),
  ],
  werewolf: [
    "#64748b",
    "#0f172a",
    circle(196, 56, 34, "#fef9c3") +
      both(shape("M60 122L50 40l54 40z", "#78716c") + shape("M70 96L66 62l24 20z", "#d6a5a5")) +
      shape(
        "M128 66c50 0 76 32 78 66l14 24-20 4 4 22-24-2-10 22-42 20-42-20-10-22-24 2 4-22-20-4 14-24c2-34 28-66 78-66z",
        "#78716c",
      ) +
      oval(128, 170, 40, 32, "#d6d3d1") +
      both(
        line("M80 116l30 12", "#44403c", 8) +
          circle(98, 138, 12, "#fde047") +
          circle(100, 138, 5, INK),
      ) +
      nose(158) +
      line("M100 178q28 16 56 0", INK, 6) +
      both(shape("M104 180l14 4-6 16z", "#fff")),
  ],
  witch: [
    "#fdba74",
    "#9a3412",
    both(shape("M72 110q-30 60-20 108l44-10V110z", "#7e22ce")) +
      circle(128, 148, 60, "#fcd9b6") +
      shape("M68 140q10-34 60-32t60 32q-30-6-46-24-30 22-74 24z", "#7e22ce") +
      eyes(104, 148, 9) +
      cheeks(88, 168) +
      smile(172, 14) +
      circle(152, 166, 3, "#92400e") +
      shape("M80 100q30-20 34-50 4-26 46-34-14 14-6 26 12 34 26 58z", "#1f2937") +
      shape("M82 86q46 16 98 0l8 18H74z", "#22c55e") +
      rect(116, 86, 24, 20, 4, "none", 'stroke="#fde047" stroke-width="5"') +
      oval(128, 108, 88, 13, "#1f2937"),
  ],
  clown: [
    "#22d3ee",
    "#4338ca",
    both(
      circle(56, 118, 30, "#f97316") +
        circle(66, 84, 26, "#f97316") +
        circle(50, 150, 24, "#f97316"),
    ) +
      circle(128, 146, 70, "#fff7ed") +
      both(shape("M100 104l12 32-12 32-12-32z", "#38bdf8")) +
      eyes(100, 136, 10) +
      oval(128, 188, 42, 22, "#ef4444") +
      line("M100 184q28 22 56 0", "#7f1d1d", 6) +
      circle(128, 156, 17, "#ef4444") +
      circle(133, 150, 5, "#fff") +
      shape("M100 80l34-52 26 54z", "#facc15") +
      circle(134, 28, 11, "#ec4899"),
  ],
  detective: [
    "#a8a29e",
    "#44403c",
    circle(128, 150, 66, "#fcd9b6") +
      eyes(102, 146, 10) +
      circle(154, 146, 26, "#bae6fd", 'fill-opacity=".45" stroke="#1c1917" stroke-width="7"') +
      line("M172 166l28 34", "#1c1917", 10) +
      line("M92 184q18-14 36-2 18-12 36 2", "#7c4a21", 11) +
      shape("M56 114q4-66 72-66t72 66z", "#b08968") +
      line("M92 58q-8 26-8 54M128 50v62M164 58q8 26 8 54M66 84q62-16 124 0", "#7f5539", 4) +
      shape("M34 128q12-28 48-30h92q36 2 48 30-94-28-188 0z", "#8d6e4f") +
      circle(128, 46, 8, "#7f5539"),
  ],
  agent: [
    "#cbd5e1",
    "#475569",
    shape("M44 290V244q4-48 56-54h56q52 6 56 54v46z", "#111827") +
      shape("M100 188h56l-28 60z", "#fff") +
      both(shape("M128 206l-24-12v26z", "#dc2626")) +
      circle(128, 130, 62, "#b97a56") +
      shape("M66 128q-8-72 62-72t62 72q-10-10-14-30-50 6-78-12-20 10-32 42z", "#1c1917") +
      both(rect(74, 118, 48, 30, 12, "#0f172a") + line("M84 126l10-2", "#64748b", 5)) +
      line("M118 126h20", "#0f172a", 7) +
      line("M114 168q18 6 30-4", INK, 6),
  ],
  gangster: [
    "#fcd34d",
    "#78350f",
    shape("M40 290V246q6-48 60-52h56q54 4 60 52v44z", "#374151") +
      line("M74 210v80M98 204v86M158 204v86M182 210v80", "#9ca3af", 3) +
      circle(128, 146, 62, "#f1c6a0") +
      eyes(104, 146, 9) +
      line("M100 172q14-10 28 0 14-10 28 0", "#292524", 10) +
      shape("M70 106q-2-60 34-58 24 12 48 0 36-2 34 58z", "#1f2937") +
      rect(68, 90, 120, 18, 2, "#f8fafc") +
      oval(128, 112, 92, 14, "#1f2937"),
  ],
  bandit: [
    "#f87171",
    "#1f2937",
    circle(128, 136, 78, "#18181b") +
      rect(64, 112, 128, 44, 22, "#fcd9b6") +
      eyes(100, 134, 11) +
      both(line("M84 114l24 6", INK, 5)) +
      oval(128, 182, 24, 11, "#fcd9b6") +
      line("M114 182q14 6 28 0", INK, 5) +
      line("M100 72q28-10 56 0", "#3f3f46", 5) +
      `<g transform="rotate(-14 200 210)">${rect(164, 186, 74, 42, 6, "#4ade80")}${circle(201, 207, 12, "#15803d")}${line("M174 207h4M224 207h4", "#15803d", 6)}</g>`,
  ],
  chemist: [
    "#a7f3d0",
    "#047857",
    circle(128, 140, 84, "#facc15") +
      circle(128, 146, 64, "#fcd9b6") +
      both(
        circle(98, 134, 30, "#334155") +
          circle(98, 134, 21, "#bae6fd") +
          circle(98, 136, 9, INK) +
          circle(102, 131, 3, "#fff"),
      ) +
      rect(118, 126, 20, 12, 4, "#334155") +
      line("M52 126h18M186 126h18", "#334155", 10) +
      line("M106 176q22 14 44 0", INK, 6) +
      shape("M184 176h24v18l20 38q2 8-6 8h-52q-8 0-6-8l20-38z", "#e0f2fe") +
      shape("M178 212h36l12 22h-60z", "#a855f7") +
      circle(190, 202, 5, "#a855f7") +
      rect(180, 170, 32, 9, 4, "#94a3b8"),
  ],
  doctor: [
    "#7dd3fc",
    "#0f766e",
    shape("M46 290V246q4-46 54-52h56q50 6 54 52v44z", "#f8fafc") +
      circle(128, 136, 66, "#8d5a3b") +
      both(line("M100 196q-10 24 8 34", "#334155", 6)) +
      circle(152, 232, 10, "#334155") +
      eyes(102, 134, 10) +
      shape("M70 152q58 18 116 0-2 50-58 50t-58-50z", "#5eead4") +
      line("M92 172h72M96 184h64", "#0f766e", 3) +
      shape("M62 116q2-62 66-62t66 62q-66-24-132 0z", "#14b8a6") +
      rect(120, 66, 16, 34, 3, "#fff") +
      rect(111, 75, 34, 16, 3, "#fff"),
  ],
  knight: [
    "#fca5a5",
    "#7f1d1d",
    shape("M124 60q-6-46 40-50 40 0 50 44-32-20-46 2-10 16-30 12z", "#dc2626") +
      shape("M56 206V122q4-68 72-70 68 2 72 70v84q-72 30-144 0z", "#cbd5e1") +
      shape("M128 52q68 2 72 70v84q-34 14-72 15z", "#94a3b8") +
      rect(62, 112, 132, 34, 10, "#0f172a") +
      eyes(100, 129, 0) +
      both(circle(100, 129, 9, "#fde047")) +
      rect(121, 56, 14, 164, 5, "#e2e8f0") +
      both(
        circle(92, 172, 5, "#334155") +
          circle(108, 184, 5, "#334155") +
          circle(92, 194, 5, "#334155"),
      ),
  ],
  queen: [
    "#c4b5fd",
    "#1e40af",
    both(shape("M70 110q-34 70-16 124h50V110z", "#f1f5f9")) +
      circle(128, 150, 62, "#fcd9b6") +
      shape("M64 156q0-64 64-64t64 64q-46-6-64-40-18 34-64 40z", "#f1f5f9") +
      eyes(104, 156, 9) +
      both(line("M90 150l-8-6", INK, 4)) +
      cheeks(88, 176) +
      line("M114 180q14 10 28 0", "#be123c", 7) +
      shape("M74 100L62 44l32 24 34-42 34 42 32-24-12 56q-54-16-108 0z", "#fbbf24") +
      circle(128, 74, 10, "#e11d48") +
      both(circle(90, 82, 6, "#38bdf8") + circle(62, 42, 7, "#fde68a")) +
      circle(128, 26, 7, "#fde68a"),
  ],
  dragon: [
    "#fdba74",
    "#7c2d12",
    both(
      shape("M88 84Q54 70 58 24q14 30 52 42z", "#fef3c7") +
        shape("M62 134l-40-20 16 32-20 16 44 8z", "#b91c1c"),
    ) +
      shape(
        "M128 60c48 0 72 34 70 74-2 18-14 28-18 46-6 30-26 42-52 42s-46-12-52-42c-4-18-16-28-18-46-2-40 22-74 70-74z",
        "#dc2626",
      ) +
      shape("M112 66l16-24 16 24-16 34z", "#f59e0b") +
      both(
        shape("M76 118q26-6 38 16-10 18-28 10-10-8-10-26z", "#fde047") + oval(97, 132, 4, 11, INK),
      ) +
      oval(128, 186, 42, 28, "#f87171") +
      both(oval(112, 176, 5, 7, "#7f1d1d") + shape("M98 200l14 4-6 14z", "#fff")) +
      line("M96 198q32 14 64 0", "#7f1d1d", 5),
  ],
  viking: [
    "#93c5fd",
    "#1e3a8a",
    both(shape("M70 98Q22 92 24 34q18 34 62 34z", "#fef3c7")) +
      circle(128, 140, 64, "#fcd9b6") +
      shape(
        "M62 142q66 14 132 0 6 52-24 74l-14 6-10 18-18-12-18 12-10-18-14-6q-30-22-24-74z",
        "#ea580c",
      ) +
      shape("M102 168q26-16 52 0 0 18-26 18t-26-18z", "#fcd9b6") +
      line("M114 174q14 8 28 0", INK, 5) +
      eyes(102, 134, 9) +
      both(line("M88 116l24 4", "#9a3412", 8)) +
      shape("M62 112q2-64 66-64t66 64z", "#94a3b8") +
      rect(56, 98, 144, 18, 8, "#64748b") +
      rect(119, 46, 18, 98, 6, "#64748b") +
      both(circle(78, 107, 4, "#e2e8f0") + circle(104, 107, 4, "#e2e8f0")),
  ],
  samurai: [
    "#fda4af",
    "#9f1239",
    both(
      shape("M66 104l-38 20 10 60 34 10z", "#1e293b") +
        shape("M112 60Q78 50 74 12q22 26 54 30z", "#fbbf24"),
    ) +
      circle(128, 146, 64, "#fcd9b6") +
      eyes(102, 142, 9) +
      both(line("M84 124l28 8", INK, 7)) +
      shape("M70 160q58-16 116 0-4 56-58 58-54-2-58-58z", "#b91c1c") +
      line("M96 184q32-14 64 0", "#450a0a", 7) +
      both(shape("M102 184l12-4-4 16z", "#fff") + line("M84 170l14 6", "#fbbf24", 4)) +
      shape("M56 118q0-68 72-68t72 68q-72-24-144 0z", "#1e293b") +
      line("M96 58q-12 20-14 46M128 52v50M160 58q12 20 14 46", "#475569", 4) +
      circle(128, 76, 13, "#fbbf24"),
  ],
  elf: [
    "#bbf7d0",
    "#166534",
    both(
      shape("M78 126Q34 116 18 76q44 2 70 30z", "#fcd9b6") +
        shape("M70 114q-10 60 0 108l30-6V104z", "#fde68a"),
    ) +
      circle(128, 142, 60, "#fcd9b6") +
      shape("M66 144q-2-74 62-76 64 2 62 76-44-10-62-52-18 42-62 52z", "#fde68a") +
      line("M72 116q34 4 56-20 22 24 56 20", "#a16207", 5) +
      shape("M128 90l10 14-10 14-10-14z", "#10b981") +
      eyes(104, 146, 9) +
      cheeks(88, 166) +
      smile(170, 12),
  ],
  spacepilot: [
    "#fb7185",
    "#1e1b4b",
    both(circle(34, 74, 4, "#fff") + circle(52, 34, 3, "#fff")) +
      circle(128, 138, 80, "#f8fafc") +
      shape("M114 58h28v52h-28z", "#f97316") +
      both(circle(52, 146, 20, "#f97316") + circle(52, 146, 10, "#fff")) +
      circle(128, 150, 58, "#8d5a3b") +
      shape("M66 128q62-36 124 0l-6 26q-56-20-112 0z", "#22d3ee", 'fill-opacity=".8"') +
      line("M84 128q20-10 40-11", "#fff", 5) +
      eyes(104, 144, 9) +
      smile(174, 16) +
      line("M60 166q10 28 44 26", "#334155", 6) +
      circle(106, 192, 7, "#334155"),
  ],
  cyborg: [
    "#38bdf8",
    "#701a75",
    circle(128, 142, 72, "#fcd9b6") +
      shape("M128 70a72 72 0 0 1 0 144l-10-34 14-26-12-32 12-24z", "#94a3b8") +
      shape("M56 136C50 66 90 54 128 56l4 42q-46-4-76 38z", "#ec4899") +
      circle(100, 138, 10, INK) +
      circle(103, 134, 3, "#fff") +
      circle(158, 138, 22, "#1e293b") +
      circle(158, 138, 12, "#ef4444") +
      circle(162, 133, 4, "#fff") +
      line("M106 180q10 8 24 6", INK, 6) +
      line("M134 186h28M144 178v14M154 178v14", "#334155", 4) +
      line("M174 98l-14-8v-14M190 172h-14l-8 10", "#22d3ee", 4) +
      circle(196, 146, 7, "#475569"),
  ],
  explorer: [
    "#fde68a",
    "#4d7c0f",
    shape("M58 290V246q8-44 50-50h40q42 6 50 50v44z", "#a16207") +
      circle(128, 148, 62, "#e0a97c") +
      shape("M72 164q56 26 112 0-6 48-56 48t-56-48z", "#8a5a34", 'opacity=".55"') +
      eyes(104, 144, 9) +
      line("M112 180q18 10 34-4", INK, 6) +
      line("M150 160l18 10", "#9f5b34", 4) +
      shape("M74 104q-2-58 38-56 16 14 34 0 40 0 36 56z", "#78350f") +
      rect(74, 88, 108, 16, 2, "#451a03") +
      shape("M26 106q50-14 102-14t102 14q-10 20-42 14-60-12-120 0-32 6-42-14z", "#92400e"),
  ],
  cowboy: [
    "#fdba74",
    "#be123c",
    circle(128, 144, 64, "#fcd9b6") +
      eyes(102, 144, 9) +
      line("M92 176q20-18 36-2 16-16 36 2", "#78350f", 11) +
      shape("M66 190q62 26 124 0l-10 26-52 34-52-34z", "#dc2626") +
      both(circle(104, 214, 4, "#fff") + circle(120, 230, 4, "#fff")) +
      shape("M80 104q-4-68 30-66 18 12 36 0 34-2 30 66z", "#b45309") +
      rect(80, 88, 96, 14, 2, "#7c2d12") +
      shape("M128 84l4 8 9 1-7 6 2 9-8-4-8 4 2-9-7-6 9-1z", "#fde047") +
      shape("M18 78q8 28 60 24h100q52 4 60-24 0 50-52 48-58-18-116 0-52 2-52-48z", "#92400e"),
  ],
  racer: [
    "#fef08a",
    "#c2410c",
    circle(128, 138, 82, "#2563eb") +
      shape("M108 57q20-4 40 0v52h-40z", "#fff") +
      rect(58, 106, 140, 72, 32, "#0f172a") +
      rect(66, 114, 124, 56, 26, "#fcd9b6") +
      eyes(102, 142, 10) +
      both(line("M88 124l22 4", INK, 5)) +
      line("M62 100q66-18 132 0", "#f8fafc", 11) +
      rect(94, 192, 68, 16, 8, "#1e3a8a") +
      [106, 122, 138, 154].map((x) => line(`M${x - 2} 196v8`, "#93c5fd", 4)).join(""),
  ],
  mermaid: [
    "#99f6e4",
    "#0369a1",
    both(shape("M74 100q-44 50-22 90-14 24 6 46l48-12V100z", "#f472b6")) +
      circle(128, 144, 60, "#fcd9b6") +
      shape("M64 150q-6-80 64-84 70 4 64 84-16-6-24-30-40 6-60-20-12 38-44 50z", "#f472b6") +
      eyes(104, 148, 10) +
      cheeks(88, 170) +
      smile(172, 13) +
      shape("M172 62l7 16 18 2-13 12 4 17-16-9-15 9 3-17-13-12 18-2z", "#fbbf24") +
      both(
        circle(34, 60, 7, "none", 'stroke="#fff" stroke-width="4"') +
          circle(50, 32, 4, "none", 'stroke="#fff" stroke-width="3"'),
      ),
  ],
  fox: [
    "#2dd4bf",
    "#0f766e",
    both(
      shape("M62 128L58 48q0-8 8-4l52 38z", "#f97316") + shape("M72 100L70 64l28 22z", "#7c2d12"),
    ) +
      shape("M128 74c48 0 78 30 78 62 0 28-42 74-78 74s-78-46-78-74c0-32 30-62 78-62z", "#f97316") +
      both(shape("M50 138c30-6 60 10 78 72-36 0-76-42-78-72z", "#fff7ed")) +
      eyes(96, 134) +
      circle(128, 200, 12, INK),
  ],
  cat: [
    "#a78bfa",
    "#6d28d9",
    both(shape("M56 130V54q0-9 8-4l50 32z", "#475569") + shape("M70 96V74l24 16z", "#f9a8d4")) +
      oval(128, 142, 78, 68, "#475569") +
      shape("M116 75h24l-4 34h-16z", "#334155") +
      both(
        circle(96, 134, 17, "#bef264") +
          oval(96, 134, 6, 14, INK) +
          line("M40 150l34 6M42 176l34-6", "#e2e8f0", 4),
      ) +
      nose(156, "#f9a8d4") +
      muzzle(162).replace(INK, "#e2e8f0"),
  ],
  bear: [
    "#fbbf24",
    "#d97706",
    both(circle(72, 82, 28, "#92400e") + circle(72, 82, 15, "#d6a06a")) +
      circle(128, 142, 76, "#92400e") +
      oval(128, 168, 38, 30, "#f1cfa3") +
      eyes(98, 130) +
      oval(128, 154, 14, 10, INK) +
      muzzle(162),
  ],
  dog: [
    "#60a5fa",
    "#1d4ed8",
    oval(128, 138, 70, 74, "#fdf2e3") +
      shape("M128 65c44 0 70 30 70 72-26 10-48-14-52-70z", "#b45309") +
      both(shape("M70 84C38 78 28 118 38 152c5 18 26 18 32 0 5-18 14-40 10-60z", "#78350f")) +
      eyes(100, 128) +
      shape("M116 176h24v16a12 12 0 0 1-24 0z", "#fb7185") +
      oval(128, 152, 16, 11, INK) +
      muzzle(162),
  ],
  bunny: [
    "#fda4af",
    "#e11d48",
    both(oval(96, 66, 20, 50, "#f8fafc") + oval(96, 70, 10, 36, "#fda4af")) +
      circle(128, 152, 68, "#f8fafc") +
      eyes(102, 142) +
      cheeks(82, 168) +
      rect(117, 176, 22, 18, 4, "#fff", `stroke="${INK}" stroke-width="4"`) +
      line("M128 178v14", INK, 3) +
      nose(160, "#fb7185") +
      muzzle(164),
  ],
  owl: [
    "#818cf8",
    "#312e81",
    both(shape("M58 116L52 58q26 4 52 22z", "#7c4a21")) +
      oval(128, 146, 76, 76, "#8b5a2b") +
      oval(128, 194, 44, 30, "#e7c79a") +
      both(
        circle(94, 128, 34, "#fef3c7") +
          circle(94, 128, 20, "#f59e0b") +
          circle(94, 128, 11, INK) +
          circle(99, 122, 4, "#fff"),
      ) +
      shape("M114 144h28l-14 26z", "#fb923c"),
  ],
  frog: [
    "#f9a8d4",
    "#be185d",
    both(
      circle(82, 88, 30, "#4ade80") +
        circle(82, 86, 19, "#fff") +
        circle(84, 88, 10, INK) +
        circle(88, 84, 3, "#fff"),
    ) +
      oval(128, 150, 84, 62, "#4ade80") +
      cheeks(74, 164) +
      line("M82 152q46 42 92 0", INK, 7) +
      both(circle(120, 132, 3, "#166534")),
  ],
  penguin: [
    "#7dd3fc",
    "#0284c7",
    circle(128, 142, 78, "#1e293b") +
      both(oval(104, 150, 36, 44, "#f8fafc")) +
      oval(128, 178, 46, 34, "#f8fafc") +
      eyes(102, 138) +
      cheeks(80, 166) +
      shape("M108 154q20-14 40 0-8 22-20 22t-20-22z", "#fbbf24"),
  ],
  panda: [
    "#86efac",
    "#15803d",
    both(circle(70, 82, 27, "#1f2937")) +
      circle(128, 144, 76, "#f8fafc") +
      both(
        `<g transform="rotate(28 96 134)">${oval(96, 134, 19, 25, "#1f2937")}</g>` +
          circle(100, 132, 8, "#fff") +
          circle(101, 133, 4, INK),
      ) +
      oval(128, 160, 12, 8, INK) +
      muzzle(166),
  ],
  lion: [
    "#38bdf8",
    "#075985",
    Array.from({ length: 12 }, (_, i) =>
      circle(
        128 + 74 * Math.cos((i * Math.PI) / 6),
        138 + 74 * Math.sin((i * Math.PI) / 6),
        27,
        "#c2410c",
      ),
    ).join("") +
      circle(128, 140, 68, "#fbbf24") +
      both(circle(108, 168, 20, "#fef3c7")) +
      eyes(100, 130) +
      nose(152, "#7c2d12") +
      muzzle(160),
  ],
  koala: [
    "#fdba74",
    "#ea580c",
    both(circle(60, 106, 38, "#94a3b8") + circle(60, 106, 22, "#fbcfe8")) +
      oval(128, 144, 70, 68, "#94a3b8") +
      eyes(94, 134) +
      oval(128, 150, 17, 26, "#334155") +
      smile(186, 13) +
      cheeks(80, 164),
  ],
  dino: [
    "#fde047",
    "#ca8a04",
    shape("M78 92l10-34 20 20 20-30 20 30 20-20 10 34z", "#f97316") +
      oval(128, 146, 76, 70, "#22c55e") +
      oval(128, 176, 56, 34, "#86efac") +
      eyes(94, 126, 11) +
      both(circle(114, 158, 4, "#166534")) +
      line("M88 176q40 30 80 0", INK, 6) +
      shape("M104 184l7 14 7-10zM138 188l7 10 7-14z", "#fff"),
  ],
  popcorn: [
    "#f87171",
    "#991b1b",
    [
      [78, 88, 26],
      [112, 66, 28],
      [152, 68, 28],
      [182, 92, 24],
      [130, 92, 30],
    ]
      .map(([x, y, r]) => circle(x, y, r, "#fef3c7") + circle(x + 7, y + 6, r / 3, "#fcd34d"))
      .join("") +
      shape("M58 104h140l-16 106q-1 8-9 8H83q-8 0-9-8z", "#f8fafc") +
      shape("M80 104h22l6 114H93zM154 104h22l-13 114h-15z", "#ef4444") +
      rect(54, 98, 148, 16, 8, "#fff") +
      eyes(106, 154) +
      smile(172, 14),
  ],
  clapper: [
    "#94a3b8",
    "#334155",
    rect(48, 108, 160, 104, 14, "#111827") +
      `<g transform="rotate(-10 50 104)">${rect(48, 72, 160, 32, 8, "#f8fafc")}${[60, 100, 140, 180].map((x) => shape(`M${x} 72h18l-16 32h-18z`, "#111827")).join("")}</g>` +
      both(circle(100, 148, 13, "#fff") + circle(102, 149, 6, "#111827")) +
      line("M108 178q20 18 40 0", "#fff", 7),
  ],
  robot: [
    "#5eead4",
    "#0e7490",
    line("M128 78V50", "#475569", 8) +
      circle(128, 44, 12, "#f43f5e") +
      both(rect(36, 122, 20, 48, 8, "#64748b")) +
      rect(50, 76, 156, 134, 34, "#cbd5e1") +
      rect(68, 98, 120, 62, 26, "#0f172a") +
      both(circle(100, 129, 13, "#22d3ee") + circle(104, 125, 4, "#fff")) +
      rect(94, 176, 68, 16, 8, "#475569") +
      [112, 128, 144].map((x) => line(`M${x} 178v12`, "#cbd5e1", 3)).join(""),
  ],
  ghost: [
    "#c084fc",
    "#581c87",
    shape("M56 212V126a72 72 0 0 1 144 0v86q-12 14-24 0t-24 0-24 0-24 0-24 0-24 0z", "#f8fafc") +
      eyes(102, 124, 12) +
      cheeks(80, 148) +
      oval(128, 156, 12, 16, INK),
  ],
  alien: [
    "#4338ca",
    "#0f172a",
    both(line("M104 84L86 52", "#84cc16", 7) + circle(84, 48, 11, "#fde047")) +
      both(circle(44, 200, 3, "#fff") + circle(38, 90, 4, "#fff")) +
      shape(
        "M128 68c52 0 82 30 78 68-4 40-46 78-78 78s-74-38-78-78c-4-38 26-68 78-68z",
        "#a3e635",
      ) +
      both(
        `<g transform="rotate(-24 94 138)">${oval(94, 138, 18, 28, INK)}</g>` +
          circle(99, 126, 6, "#fff"),
      ) +
      smile(182, 12),
  ],
  astronaut: [
    "#1e3a8a",
    "#020617",
    both(
      circle(36, 60, 4, "#fff") + circle(60, 28, 3, "#fff") + rect(34, 122, 22, 50, 10, "#94a3b8"),
    ) +
      circle(128, 142, 84, "#f1f5f9") +
      rect(62, 92, 132, 98, 46, "#0f172a") +
      rect(70, 100, 116, 82, 38, "#fcd9b6") +
      eyes(106, 136, 9) +
      cheeks(90, 156) +
      smile(154, 12) +
      rect(112, 196, 32, 14, 7, "#ef4444"),
  ],
  ninja: [
    "#fb923c",
    "#b91c1c",
    shape("M190 96l44-22-8 30 18 20-48-8z", "#ef4444") +
      circle(128, 140, 78, "#1f2937") +
      rect(54, 112, 148, 52, 26, "#fcd9b6") +
      rect(50, 88, 156, 22, 6, "#ef4444") +
      both(line("M84 118l26 8", INK, 7)) +
      eyes(100, 140, 10),
  ],
  pirate: [
    "#67e8f9",
    "#155e75",
    circle(128, 148, 70, "#fcd9b6") +
      shape("M88 172q40-14 80 0 10 46-40 46t-40-46z", "#7c2d12") +
      shape("M108 180q20 14 40 0-4 16-20 16t-20-16z", "#fff") +
      shape("M36 112q30-70 92-70t92 70q-92-34-184 0z", "#111827") +
      circle(128, 74, 13, "#fff") +
      both(circle(123, 73, 3.5, "#111827")) +
      rect(121, 82, 14, 9, 3, "#fff") +
      line("M64 116l122 34", "#111827", 6) +
      oval(98, 140, 21, 18, "#111827") +
      circle(156, 140, 10, INK) +
      circle(159, 136, 3, "#fff"),
  ],
  wizard: [
    "#f0abfc",
    "#86198f",
    both(shape("M66 150q-6 60 62 74V150z", "#e2e8f0")) +
      circle(128, 142, 56, "#fcd9b6") +
      shape("M80 160q48-18 96 0 0 62-48 66-48-4-48-66z", "#f8fafc") +
      line("M114 172q14 10 28 0") +
      eyes(106, 142, 8) +
      shape("M126 18q8-6 12 4l40 88H76z", "#4f46e5") +
      oval(128, 110, 84, 15, "#3730a3") +
      shape("M128 52l6 13 14 2-10 10 2 14-12-7-12 7 2-14-10-10 14-2z", "#fde047"),
  ],
  monster: [
    "#a3e635",
    "#3f6212",
    both(shape("M72 92Q46 78 54 44q20 10 44 36z", "#fef3c7")) +
      shape(
        "M50 214V146a78 78 0 0 1 156 0v68l-19-14-20 14-20-14-19 14-19-14-20 14-20-14z",
        "#8b5cf6",
      ) +
      circle(128, 126, 34, "#fff") +
      circle(128, 128, 17, "#0ea5e9") +
      circle(128, 128, 9, INK) +
      circle(134, 121, 5, "#fff") +
      shape("M86 172h84q-8 28-42 28t-42-28z", INK) +
      shape("M96 172l8 12 8-12zM144 172l8 12 8-12z", "#fff"),
  ],
  hero: [
    "#fcd34d",
    "#dc2626",
    circle(128, 144, 70, "#e0a97c") +
      shape(
        "M56 140C46 70 92 48 134 54q58 2 66 86-14-34-34-44-50 20-90 4-14 14-20 40z",
        "#3f1d0b",
      ) +
      shape(
        "M56 122q36-10 72 6 36-16 72-6 4 40-34 42-26 0-38-20-12 20-38 20-38-2-34-42z",
        "#2563eb",
      ) +
      both(oval(98, 138, 16, 12, "#fff") + circle(101, 138, 7, INK)) +
      smile(180, 16),
  ],
  unicorn: [
    "#f9a8d4",
    "#7c3aed",
    shape("M128 14l17 66h-34z", "#fde047") +
      line("M117 56l20-6M114 72l28-8", "#f59e0b", 4) +
      both(
        shape("M66 104L62 56q26 8 42 30z", "#f8fafc") + shape("M74 92L73 70l16 14z", "#f9a8d4"),
      ) +
      oval(128, 144, 70, 74, "#f8fafc") +
      shape("M128 74q46-8 66 30 16 34 2 78-20-18-18-46-30-10-50-62z", "#22d3ee") +
      shape("M128 74q34 0 52 28 14 24 8 52-18-10-22-30-24-14-38-50z", "#f472b6") +
      eyes(98, 138) +
      cheeks(80, 164) +
      oval(128, 186, 36, 24, "#fbcfe8") +
      both(circle(116, 180, 4, "#be185d")) +
      smile(190, 11),
  ],
};

function svg(name, [from, to, drawing]) {
  return `<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 256 256">
<defs><linearGradient id="${name}" x1="0" y1="0" x2="1" y2="1"><stop stop-color="${from}"/><stop offset="1" stop-color="${to}"/></linearGradient></defs>
<rect width="256" height="256" fill="url(#${name})"/><g transform="translate(128 132) scale(.88) translate(-128 -134)">${drawing}</g></svg>`;
}

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 512, height: 512 } });
async function write(file, markup) {
  await page.setContent(
    `<style>*{margin:0}svg{display:block;width:512px;height:512px}</style>${markup}`,
  );
  writeFileSync(path.join(outDir, file), await page.screenshot({ omitBackground: true }));
}
for (const [name, avatar] of Object.entries(AVATARS)) {
  await write(`farm-davyflix-${name}.png`, svg(name, avatar));
}
// The older numbered avatars are SVG; the apps show these copies.
for (let i = 1; i <= 8; i++) {
  await write(`avatar-${i}.png`, readFileSync(path.join(publicDir, `avatar-${i}.svg`), "utf8"));
}
await browser.close();
