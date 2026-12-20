export function isWindowsPlatform(): boolean {
  if (typeof window !== "undefined" && window.OLLAMAX_PLATFORM) {
    return window.OLLAMAX_PLATFORM === "windows";
  }

  return (
    typeof navigator !== "undefined" &&
    navigator.platform.toLowerCase().includes("win")
  );
}
