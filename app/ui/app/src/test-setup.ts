// Tests assert the English source copy; pin the UI language to English so the
// suite does not depend on the host locale (audit 14 P1-2 / 29 P1-2).
import { setLanguage } from "@/i18n";

setLanguage("en");

// Pin a deterministic default platform so desktop component tests behave the
// same on macOS, Linux and Windows hosts. Tests that need Windows stub
// window.OLLAMAX_PLATFORM (or navigator) explicitly.
if (typeof navigator !== "undefined") {
  try {
    Object.defineProperty(navigator, "platform", {
      value: "MacIntel",
      configurable: true,
    });
  } catch {
    // Node versions with a non-configurable navigator keep their value.
  }
}
