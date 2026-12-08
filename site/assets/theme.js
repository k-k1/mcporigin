// Runs before the stylesheet so a saved preference is in place before the first paint.
(() => {
  // HTML may arrive just before a deployment removes its versioned assets. This script has
  // a stable URL and no imports, so it can retry the page once even across that boundary.
  document.addEventListener("error", (event) => {
    const target = event.target;
    const href = target.tagName === "SCRIPT" ? target.src
      : target.tagName === "LINK" && target.relList.contains("stylesheet") ? target.href : null;
    if (!href) return;
    const url = new URL(href);
    const version = /^\/site-assets\/([a-f0-9]{64})\//.exec(url.pathname)?.[1];
    if (!version || url.origin !== location.origin) return;
    const key = `mcporigin-asset-retry:${version}`;
    try {
      if (sessionStorage.getItem(key)) return;
      sessionStorage.setItem(key, "1");
    } catch {
      // With storage disabled there is no safe way to tell whether this was already retried.
      return;
    }
    location.reload();
  }, true);

  const key = "mcporigin-theme";
  const root = document.documentElement;
  try {
    const saved = localStorage.getItem(key);
    if (saved === "light" || saved === "dark") root.dataset.theme = saved;
  } catch {
    // Storage can be unavailable. The system preference still works.
  }

  document.addEventListener("DOMContentLoaded", () => {
    const label = document.querySelector(".theme-control");
    if (!label || !CSS.supports("color", "light-dark(white, black)")) return;
    const picker = label.querySelector("select");
    picker.value = root.dataset.theme || "system";
    label.hidden = false;
    picker.addEventListener("change", () => {
      const theme = picker.value;
      if (theme === "system") delete root.dataset.theme;
      else root.dataset.theme = theme;
      try {
        if (theme === "system") localStorage.removeItem(key);
        else localStorage.setItem(key, theme);
      } catch {
        // The theme can still be changed for the current document.
      }
    });
  });
})();
