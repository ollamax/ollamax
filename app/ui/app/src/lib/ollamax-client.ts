import { Ollama } from "ollama/browser";
import { OLLAMAX_HOST } from "./config";

let _ollamaxClient: Ollama | null = null;

export const ollamaxClient = new Proxy({} as Ollama, {
  get(_target, prop) {
    if (!_ollamaxClient) {
      _ollamaxClient = new Ollama({
        host: OLLAMAX_HOST,
      });
    }
    const value = _ollamaxClient[prop as keyof Ollama];
    return typeof value === "function" ? value.bind(_ollamaxClient) : value;
  },
});
