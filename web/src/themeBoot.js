/*
 * Applies this device's cached readability preferences to <html> before first
 * paint.
 *
 * Loaded as a classic, render-blocking script at the top of <head> (see
 * themeBootScript in vite.config.ts). Without it the shell and the app's first
 * frame would paint with index.html's static attributes until ThemeProvider's
 * effects run, showing anyone on a larger text size, bolder text, or high
 * contrast the wrong look first. The colour theme needs nothing here: Silo has
 * one base theme, fixed by index.html's data-theme.
 *
 * It reproduces the state ThemeProvider starts from before auth resolves: the
 * namespace of the last identity that wrote the appearance cache (see
 * `appearanceCache` in utils/storage.ts), with each value parsed the way
 * hooks/themePreferences.ts parses it. themeBoot.test.tsx checks that this
 * script and ThemeProvider agree, so a new storage key has to be added here too.
 *
 * The build minifies it but neither bundles nor transpiles it, so keep it plain
 * script syntax with no imports.
 */
(() => {
  // Storage can be unavailable (blocked site data, some private modes); a read
  // that throws is a miss, as in utils/storage.ts.
  const read = (key) => {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  };
  const owner = read("silo-ui-cache-owner") ?? "device";
  const cached = (key) => read(`${key}:${owner}`);

  const root = document.documentElement;
  const textScale = cached("silo-ui-text-scale");
  root.setAttribute(
    "data-text-scale",
    textScale === "large" || textScale === "x-large" ? textScale : "default",
  );
  root.setAttribute(
    "data-text-weight",
    cached("silo-ui-text-weight") === "strong" ? "strong" : "default",
  );
  // DavyFlix: the profile's colour theme (davyflix/theme/DavyFlixThemeProvider.tsx).
  const davyflixThemes = [
    "emerald",
    "midnight-blue",
    "crimson-cinema",
    "royal-amethyst",
    "amber-gold",
    "rose-pink",
  ];
  const davyflixTheme = cached("davyflix-ui-theme");
  root.setAttribute(
    "data-davyflix-theme",
    davyflixThemes.includes(davyflixTheme) ? davyflixTheme : "emerald",
  );
  // DavyFlix: the holiday theme on today's date (davyflix/theme/holidays.ts).
  const holidayMode = read("davyflix-holiday-mode") || "auto";
  const today = new Date();
  const month = today.getMonth() + 1;
  const day = today.getDate();
  let holiday = null;
  if (["christmas", "new-year", "valentine", "easter", "halloween"].includes(holidayMode)) {
    holiday = holidayMode;
  } else if (holidayMode !== "off") {
    if ((month === 10 && day >= 25) || (month === 11 && day <= 1)) holiday = "halloween";
    else if (month === 12 && day >= 6 && day <= 27) holiday = "christmas";
    else if ((month === 12 && day >= 28) || (month === 1 && day <= 2)) holiday = "new-year";
    else if (month === 2 && day >= 7 && day <= 14) holiday = "valentine";
    else if (month === 3 || month === 4) {
      // Palm Sunday to Easter Monday; the same sum as easterSunday in holidays.ts.
      const year = today.getFullYear();
      const div = (value, by) => Math.floor(value / by);
      const a = year % 19;
      const b = div(year, 100);
      const c = year % 100;
      const h = (19 * a + b - div(b, 4) - div(b - div(b + 8, 25) + 1, 3) + 15) % 30;
      const l = (32 + 2 * (b % 4) + 2 * div(c, 4) - h - (c % 4)) % 7;
      const n = h + l - 7 * div(a + 11 * h + 22 * l, 451) + 114;
      const fromEaster =
        (Date.UTC(year, month - 1, day) - Date.UTC(year, div(n, 31) - 1, (n % 31) + 1)) / 86400000;
      if (fromEaster >= -7 && fromEaster <= 1) holiday = "easter";
    }
  }
  if (holiday) root.setAttribute("data-davyflix-holiday", holiday);
  // A stored choice wins; with none, follow the system's increased-contrast
  // setting, as parseHighContrast does.
  const highContrast = cached("silo-ui-high-contrast");
  let prefersMore = false;
  try {
    prefersMore = matchMedia("(prefers-contrast: more)").matches;
  } catch {
    // No matchMedia: keep the default.
  }
  root.setAttribute(
    "data-high-contrast",
    highContrast === "true" || (highContrast !== "false" && prefersMore) ? "true" : "false",
  );
})();
