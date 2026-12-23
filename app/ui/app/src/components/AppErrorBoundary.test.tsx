import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { AppErrorBoundary, ErrorFallback } from "./AppErrorBoundary";

describe("AppErrorBoundary", () => {
  it("renders children when there is no error", () => {
    const html = renderToStaticMarkup(
      <AppErrorBoundary>
        <span>app content</span>
      </AppErrorBoundary>,
    );
    expect(html).toContain("app content");
    expect(html).not.toContain('role="alert"');
  });

  it("captures render errors into state", () => {
    const error = new Error("boom");
    expect(AppErrorBoundary.getDerivedStateFromError(error)).toEqual({ error });
  });

  it("renders a recoverable fallback with the error message", () => {
    const onReset = vi.fn();
    const html = renderToStaticMarkup(
      <ErrorFallback message="boom" onReset={onReset} />,
    );
    expect(html).toContain('role="alert"');
    expect(html).toContain("boom");
    expect(html).toContain("<button");
    expect(html).toMatch(/>(Retry|重试)</);
  });
});
