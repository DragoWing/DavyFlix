import { createRoot } from "react-dom/client";
// The stylesheets come first: the browser orders cascade layers by first
// appearance, so a layered stylesheet that App's imports pull in ahead of
// app.css (Tailwind's layers) would put `base` above `utilities`.
import "./fonts.css";
import "./app.css";
import App from "./App";
import { installPreloadErrorReload } from "./lib/reloadOnPreloadError";
import { initPointerCapability } from "./lib/pointerCapability";
import { installLinkTokenHandling } from "./lib/linkToken";
// DavyFlix: per-profile colour themes and layout refinements, after app.css.
import "./davyflix/theme/davyflix-themes.css";

// First, so nothing that reads the address sees a reset or invitation token.
installLinkTokenHandling();
installPreloadErrorReload();
// Before render, so the first paint already knows whether hover reveals apply.
initPointerCapability();

const root = document.getElementById("root");
if (root === null) throw new Error("Root element #root not found");
createRoot(root).render(<App />);
