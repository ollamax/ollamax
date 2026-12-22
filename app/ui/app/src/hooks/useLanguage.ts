import { useSyncExternalStore } from "react";
import {
  getLanguage,
  setLanguage,
  subscribeLanguage,
  type Language,
} from "@/i18n";

export function useLanguage(): {
  language: Language;
  setLanguage: (lang: Language) => void;
} {
  const language = useSyncExternalStore(
    subscribeLanguage,
    getLanguage,
    getLanguage,
  );
  return { language, setLanguage };
}
