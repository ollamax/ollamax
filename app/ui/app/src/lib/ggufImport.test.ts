import { describe, expect, it } from "vitest";
import {
  GGUFModelExistsError,
  formatFileSize,
  guessGGUFFields,
  isValidAuthor,
  isValidModelToken,
  sanitizeAuthor,
  sanitizeModelToken,
} from "./ggufImport";

describe("guessGGUFFields", () => {
  it("extracts common quantization suffixes into the tag", () => {
    expect(guessGGUFFields("Qwen3-8B-Q4_K_M.gguf")).toEqual({
      name: "qwen3-8b",
      tag: "q4_k_m",
    });
    expect(guessGGUFFields("deepseek-r1-distill-qwen-7b-Q8_0.gguf")).toEqual({
      name: "deepseek-r1-distill-qwen-7b",
      tag: "q8_0",
    });
    expect(guessGGUFFields("foo.IQ4_XS.gguf")).toEqual({
      name: "foo",
      tag: "iq4_xs",
    });
    expect(guessGGUFFields("llama-3.1-8b-instruct-f16.gguf")).toEqual({
      name: "llama-3.1-8b-instruct",
      tag: "f16",
    });
    expect(guessGGUFFields("gemma3-4b-BF16.GGUF")).toEqual({
      name: "gemma3-4b",
      tag: "bf16",
    });
  });

  it("falls back to the latest tag and sanitizes the name", () => {
    expect(guessGGUFFields("my model.gguf")).toEqual({
      name: "my-model",
      tag: "latest",
    });
    expect(guessGGUFFields("C:\\models\\plain.GGUF")).toEqual({
      name: "plain",
      tag: "latest",
    });
    expect(guessGGUFFields(".gguf")).toEqual({ name: "model", tag: "latest" });
  });
});

describe("token validation and sanitizing", () => {
  it("sanitizes authors and model tokens to lowercase ollama-safe names", () => {
    expect(sanitizeAuthor("  My Name! ")).toBe("my-name");
    expect(sanitizeModelToken("Qwen3 8B")).toBe("qwen3-8b");
    expect(sanitizeAuthor("___")).toBe("");
    expect(sanitizeModelToken("!!")).toBe("");
  });

  it("validates tokens the backend accepts", () => {
    expect(isValidAuthor("my-author_1")).toBe(true);
    expect(isValidAuthor("MyAuthor")).toBe(false);
    expect(isValidAuthor("bad author")).toBe(false);
    expect(isValidModelToken("qwen3-8b.q4")).toBe(true);
    expect(isValidModelToken("q4_k_m")).toBe(true);
    expect(isValidModelToken("bad/name")).toBe(false);
    expect(isValidModelToken("")).toBe(false);
  });
});

describe("formatFileSize", () => {
  it("formats bytes, KB, MB and GB", () => {
    expect(formatFileSize(512)).toBe("512 B");
    expect(formatFileSize(2048)).toBe("2 KB");
    expect(formatFileSize(1.5 * 1024 ** 2)).toBe("1.5 MB");
    expect(formatFileSize(2 * 1024 ** 3)).toBe("2.00 GB");
  });
});

describe("GGUFModelExistsError", () => {
  it("carries the conflicting model name and existing entries", () => {
    const err = new GGUFModelExistsError("me/model:q4", ["me/model:q4"]);
    expect(err.name).toBe("GGUFModelExistsError");
    expect(err.message).toBe("model_exists");
    expect(err.model).toBe("me/model:q4");
    expect(err.existing).toEqual(["me/model:q4"]);
  });
});
