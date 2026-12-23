// Settings filter logic (pure & DOM-safe, so unit tests run in node too).

export function normalizeSettingsQuery(q: string): string {
  return q.trim().toLowerCase();
}

export function matchesSettingsText(text: string, q: string): boolean {
  const needle = normalizeSettingsQuery(q);
  if (!needle) return true;
  return text.toLowerCase().includes(needle);
}

interface MinimalElement {
  style: { display: string };
  textContent: string | null;
}

interface MinimalContainer {
  querySelectorAll: (selector: string) => ArrayLike<MinimalElement>;
}

// Hides non-matching [data-settings-card] blocks via display only (no layout
// React re-render of the whole settings tree). Returns visible/total counts.
export function applySettingsFilter(
  container: unknown,
  query: string,
): { visible: number; total: number } {
  if (
    !container ||
    typeof (container as MinimalContainer).querySelectorAll !== "function"
  ) {
    return { visible: 0, total: 0 };
  }
  const cards = Array.from(
    (container as MinimalContainer).querySelectorAll("[data-settings-card]"),
  );
  let visible = 0;
  for (const el of cards) {
    const ok = matchesSettingsText(el.textContent ?? "", query);
    el.style.display = ok ? "" : "none";
    if (ok) visible++;
  }
  return { visible, total: cards.length };
}
