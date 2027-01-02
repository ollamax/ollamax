import { describe, expect, it } from "vitest";
import { buildQuickCommand, quoteArg } from "./cliCommand";

describe("cliCommand helpers", () => {
  it("quotes whitespace and backslashes for Windows paths", () => {
    expect(quoteArg("plain")).toBe("plain");
    expect(quoteArg("")).toBe('""');
    expect(quoteArg("C:\\a b\\x.gguf")).toBe('"C:\\\\a b\\\\x.gguf"');
    expect(quoteArg('say "hi"')).toBe('"say \\"hi\\""');
  });

  it("builds pull/run/create commands with proper args", () => {
    expect(buildQuickCommand("pull", { model: "qwen3:0.6b" }).command).toBe(
      "pull qwen3:0.6b",
    );
    expect(
      buildQuickCommand("run", { model: "m", prompt: "你好 世界" }).command,
    ).toBe('run m "你好 世界"');
    expect(
      buildQuickCommand("create", { model: "mine", file: "C:\\dir\\Modelfile" })
        .command,
    ).toBe("create mine -f C:\\dir\\Modelfile");
  });

  it("rejects missing required fields", () => {
    const res = buildQuickCommand("pull", { model: " " });
    expect(res.command).toBe("");
    expect(res.error).toBeTruthy();
  });

  it("adds --gguf for hf-download when files left blank", () => {
    expect(
      buildQuickCommand("hf-download", { url: "https://hf.co/a/b", files: "" })
        .command,
    ).toContain("--gguf");
  });
});
