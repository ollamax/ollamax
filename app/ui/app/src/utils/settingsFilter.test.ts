import { describe, expect, it } from "vitest";
import {
  applySettingsFilter,
  matchesSettingsText,
  normalizeSettingsQuery,
} from "./settingsFilter";

describe("settingsFilter", () => {
  it("normalizes whitespace and case", () => {
    expect(normalizeSettingsQuery("  Model  ")).toBe("model");
    expect(matchesSettingsText("Model Store 模型商店", " 商店 ")).toBe(true);
    expect(matchesSettingsText("Cloud Settings", "proxy")).toBe(false);
    expect(matchesSettingsText("Anything", "")).toBe(true);
  });

  it("toggles display on matching cards without remounting", () => {
    const makeEl = (text: string) => ({
      textContent: text,
      style: { display: "" },
    });
    const cards = [
      makeEl("模型商店 ModelScope"),
      makeEl("推理引擎 Engine"),
      makeEl("深色主题 Appearance"),
    ];
    const fakeContainer = {
      querySelectorAll: () => cards,
    };
    expect(applySettingsFilter(fakeContainer, "模型")).toEqual({
      visible: 1,
      total: 3,
    });
    expect(cards[0].style.display).toBe("");
    expect(cards[1].style.display).toBe("none");
    expect(cards[2].style.display).toBe("none");

    expect(applySettingsFilter(fakeContainer, "")).toEqual({
      visible: 3,
      total: 3,
    });
    expect(cards[1].style.display).toBe("");
  });

  it("is safe when container is null or non-DOM (node tests)", () => {
    expect(applySettingsFilter(null, "x")).toEqual({ visible: 0, total: 0 });
    expect(applySettingsFilter({}, "x")).toEqual({ visible: 0, total: 0 });
  });
});
