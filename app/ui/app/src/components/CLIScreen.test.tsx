import { act, create } from "react-test-renderer";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  getCLIStatus: vi.fn().mockResolvedValue({
    available: true,
    executable: "C:\\bin\\ollamax.exe",
  }),
  startCLIRun: vi.fn().mockResolvedValue({
    id: "cli-1",
    command: "list",
    args: ["list"],
    status: "done",
    exitCode: 0,
    output: "qwen3:0.6b",
    startedAt: new Date().toISOString(),
  }),
  getCLIRun: vi.fn(),
  cancelCLIRun: vi.fn(),
  openCLITerminal: vi.fn().mockResolvedValue({
    opened: true,
    binary: "C:\\bin\\ollamax.exe",
    command: "",
  }),
}));

vi.mock("@/api", () => ({
  getCLIStatus: mocks.getCLIStatus,
  startCLIRun: mocks.startCLIRun,
  getCLIRun: mocks.getCLIRun,
  cancelCLIRun: mocks.cancelCLIRun,
  openCLITerminal: mocks.openCLITerminal,
}));

import { CLIScreen } from "./CLIScreen";

afterEach(() => {
  vi.clearAllMocks();
});

function textOf(node: unknown): string {
  if (typeof node === "string") return node;
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (node && typeof node === "object" && "children" in node) {
    return textOf((node as { children?: unknown }).children);
  }
  if (node && typeof node === "object" && "props" in node) {
    return textOf((node as { props: { children?: unknown } }).props.children);
  }
  return "";
}

async function renderScreen() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  let renderer!: ReturnType<typeof create>;
  await act(async () => {
    renderer = create(
      <QueryClientProvider client={qc}>
        <CLIScreen />
      </QueryClientProvider>,
    );
  });
  return renderer;
}

describe("CLIScreen", () => {
  it("submits typed CLI command and renders output", async () => {
    const renderer = await renderScreen();
    const inputs = renderer.root.findAllByType("input");
    const cmdInput = inputs.find(
      (i) =>
        typeof i.props.placeholder === "string" &&
        i.props.placeholder.includes("输入子命令"),
    )!;
    expect(cmdInput).toBeTruthy();

    await act(async () => {
      cmdInput.props.onChange({ target: { value: "list" } });
    });
    const form = cmdInput.parent as unknown as {
      props: {
        onSubmit: (e: { preventDefault: () => void }) => Promise<void> | void;
      };
    };
    await act(async () => {
      await form.props.onSubmit({ preventDefault() {} });
    });
    await act(async () => {});

    expect(mocks.startCLIRun).toHaveBeenCalledWith("list");
    expect(textOf(renderer.toJSON())).toContain("qwen3:0.6b");
  });

  it("runs default quick operation (list) without typing", async () => {
    const renderer = await renderScreen();
    const runNode = renderer.root
      .findAll((n) => n.props && typeof n.props.onClick === "function")
      .find(
        (n) => textOf(n).includes("直接执行") || textOf(n).includes("Run now"),
      )!;
    expect(runNode).toBeTruthy();
    await act(async () => {
      await runNode.props.onClick();
    });
    expect(mocks.startCLIRun).toHaveBeenCalledWith("list");
  });

  it("opens a real OS terminal for interactive commands", async () => {
    const renderer = await renderScreen();
    const openNode = renderer.root
      .findAll((n) => n.props && typeof n.props.onClick === "function")
      .find(
        (n) =>
          textOf(n).includes("在真实终端打开") ||
          textOf(n).includes("Open in real terminal"),
      )!;
    expect(openNode).toBeTruthy();
    await act(async () => {
      await openNode.props.onClick();
    });
    expect(mocks.openCLITerminal).toHaveBeenCalledWith("");
  });
});
