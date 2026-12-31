import { describe, expect, it } from "vitest";
import {
  buildClientSnippet,
  generateAPIKey,
  isValidAPIKey,
  isValidPort,
  resolveBaseURLs,
} from "./runtimeConfig";

describe("runtimeConfig helpers", () => {
  it("generates high-entropy sk- + 32-char keys matching backend validation", () => {
    const k1 = generateAPIKey();
    const k2 = generateAPIKey();
    expect(k1).toMatch(/^sk-[A-Za-z0-9]{32}$/);
    expect(isValidAPIKey(k1)).toBe(true);
    expect(k1).not.toBe(k2);
    expect(isValidAPIKey("no-prefix")).toBe(false);
  });

  it("validates port ranges", () => {
    expect(isValidPort(1)).toBe(true);
    expect(isValidPort(11434)).toBe(true);
    expect(isValidPort(0)).toBe(false);
    expect(isValidPort(65536)).toBe(false);
  });

  it("resolves LAN base URLs when listening on 0.0.0.0", () => {
    const r = resolveBaseURLs({ listenHost: "0.0.0.0", port: 11500 }, [
      "192.168.1.20",
    ]);
    expect(r.lan).toBe("http://192.168.1.20:11500");
    expect(r.loopback).toBe("http://127.0.0.1:11500");

    const localOnly = resolveBaseURLs(
      { listenHost: "127.0.0.1", port: 11434 },
      ["192.168.1.20"],
    );
    expect(localOnly.lan).toBe("http://127.0.0.1:11434");
  });

  it("builds client snippets containing endpoint, key and model", () => {
    const base = "http://192.168.1.20:11500";
    for (const kind of [
      "openai-python",
      "openai-js",
      "curl",
      "claude-code",
      "codex",
    ] as const) {
      const s = buildClientSnippet(kind, {
        baseURL: base,
        apiKey: "sk-test123456",
        model: "qwen3:8b",
      });
      expect(s).toContain(base);
      expect(s).toContain("sk-test123456");
      expect(s).toContain("qwen3:8b");
    }
    expect(
      buildClientSnippet("openai-python", {
        baseURL: base + "/",
        apiKey: "sk-x1234567",
        model: "m",
      }),
    ).not.toContain("/v1/");
  });
});
