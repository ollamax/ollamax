import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { BlueprintShelf, OllamaxGlyph } from "./minimal-illustrations";

describe("minimal illustrations", () => {
  it("renders lightweight decorative inline SVG with no raster images", () => {
    for (const html of [
      renderToStaticMarkup(<OllamaxGlyph className="h-6 w-6" />),
      renderToStaticMarkup(<BlueprintShelf />),
    ]) {
      expect(html).toContain("<svg");
      expect(html).toContain('aria-hidden="true"');
      expect(html).not.toContain("<image");
      expect(html).not.toContain("data:image");
    }
  });
});
