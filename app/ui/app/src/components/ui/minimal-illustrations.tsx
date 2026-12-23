// Minimal line-art illustrations for Ollamax. Pure inline SVG (zero network,
// zero JS animation runtime); only opacity/transform are animated via CSS.

export function OllamaxGlyph({ className = "" }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 64 64"
      className={className}
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.6}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {/* Olla: a minimal cooking pot */}
      <path d="M14 30h26l-2.5 18.5a5 5 0 0 1-5 4.5h-11a5 5 0 0 1-5-4.5L14 30Z" />
      <path d="M11 30h32" />
      <path d="M11 33H7.5a3 3 0 0 0-2.5 4.6l2.5 3.9" />
      <path d="M40 33h3.5" />
      {/* Steam */}
      <path d="M21 24c0-2 2.5-3 2.5-5" />
      <path d="M29 24c0-2 2.5-3 2.5-5" />
      {/* Llama ears & long neck rising from the right */}
      <path d="M44 53V31l3.5-12 4 5 4-5 2.5 11" opacity="0.65" />
      {/* The "x" of Ollamax */}
      <path d="M46 15.5l6.5 6.5m0-6.5l-6.5 6.5" strokeWidth={1.8} />
    </svg>
  );
}

// BlueprintShelf: minimal line drawing of three model blocks on a shelf,
// used for empty states in the model store.
export function BlueprintShelf({ className = "" }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 72 56"
      className={className}
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.4}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <rect x="8" y="16" width="16" height="26" rx="2.5" />
      <rect x="28" y="10" width="16" height="32" rx="2.5" opacity="0.8" />
      <rect x="48" y="21" width="14" height="21" rx="2.5" opacity="0.6" />
      <path d="M4 44h64" />
      <path d="M11 23h10M31 18h10M51 28h8" opacity="0.5" />
    </svg>
  );
}
