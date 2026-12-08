// Runs before the stylesheet so a saved preference is in place before the first paint.
(() => {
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
