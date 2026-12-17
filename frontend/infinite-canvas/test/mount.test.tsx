// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { mount } from "../src/index";
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const text = { x: 10, y: 20, width: 200, height: 100, text: "hello" };
let instance: ReturnType<typeof mount> | undefined;
let host: HTMLElement;
beforeEach(() => {
  host = document.createElement("div");
  document.body.append(host);
  vi.stubGlobal("requestAnimationFrame", (fn: FrameRequestCallback) =>
    setTimeout(fn, 0),
  );
  vi.stubGlobal("cancelAnimationFrame", clearTimeout);
  Object.assign(HTMLElement.prototype, { setPointerCapture: () => {} });
});
afterEach(() => {
  act(() => instance?.destroy());
  host.remove();
  vi.restoreAllMocks();
});
function start(
  nodes = [text],
  locale = "en",
  load = vi.fn().mockResolvedValue(new Blob(["x"], { type: "image/png" })),
) {
  const onChange = vi.fn(),
    onReference = vi.fn();
  act(() => {
    instance = mount(host, { nodes, onChange, onReference, load, locale });
  });
  return {
    root: host.firstElementChild!.shadowRoot!,
    onChange,
    onReference,
    load,
  };
}
function click(el: Element) {
  act(() => el.dispatchEvent(new MouseEvent("click", { bubbles: true })));
}
function pointer(el: Element, type: string, x: number, y: number) {
  const e = new MouseEvent(type, {
    bubbles: true,
    clientX: x,
    clientY: y,
    button: 0,
  });
  Object.defineProperty(e, "pointerId", { value: 1 });
  act(() => el.dispatchEvent(e));
}
describe("isolated mount contract", () => {
  it("adds/deletes text; setNodes never calls onChange; destroy is idempotent", () => {
    const { root, onChange } = start();
    click(root.querySelector("button")!);
    expect(onChange.mock.lastCall![0]).toHaveLength(2);
    act(() => instance!.setNodes([text]));
    expect(root.querySelectorAll(".node")).toHaveLength(1);
    const count = onChange.mock.calls.length;
    act(() => instance!.setNodes([]));
    expect(onChange).toHaveBeenCalledTimes(count);
    act(() => {
      instance!.destroy();
      instance!.destroy();
    });
    expect(host.children).toHaveLength(0);
    expect(() => instance!.setNodes([])).toThrow("CANVAS_DESTROYED");
  });
  it("drags and resizes nodes in world coordinates", () => {
    const { root, onChange } = start();
    const node = root.querySelector(".node")!;
    pointer(node, "pointerdown", 10, 20);
    pointer(node, "pointermove", 30, 50);
    pointer(node, "pointerup", 30, 50);
    expect(onChange.mock.lastCall![0][0]).toMatchObject({ x: 30, y: 50 });
    const resize = root.querySelector(".resize")!;
    pointer(resize, "pointerdown", 0, 0);
    pointer(resize, "pointermove", 40, 20);
    pointer(resize, "pointerup", 40, 20);
    expect(onChange.mock.lastCall![0][0]).toMatchObject({
      width: 240,
      height: 120,
    });
  });
  it("zooms at the cursor and pans the actual transformed world", async () => {
    const { root } = start();
    const surface = root.querySelector(".surface")!;
    act(() =>
      surface.dispatchEvent(
        new WheelEvent("wheel", {
          bubbles: true,
          clientX: 100,
          clientY: 100,
          deltaY: -100,
        }),
      ),
    );
    expect(root.querySelector(".world")!.getAttribute("style")).toContain(
      "scale(1.1)",
    );
    pointer(surface, "pointerdown", 0, 0);
    act(() =>
      window.dispatchEvent(
        new MouseEvent("pointermove", { clientX: 30, clientY: 20 }),
      ),
    );
    await act(() => new Promise((r) => setTimeout(r, 10)));
    expect(root.querySelector(".world")!.getAttribute("style")).toContain(
      "translate(64px, 54px)",
    );
    act(() => window.dispatchEvent(new MouseEvent("pointerup")));
  });
  it("localizes controls and rejects invalid replacements", () => {
    const { root } = start([text], "zh-CN");
    expect(root.textContent).toContain("添加文字");
    expect(() => instance!.setNodes([{ ...text, asset_id: "x" }])).toThrow();
    expect(root.querySelector(".content")!.textContent).toBe("hello");
  });
  it("loads images only through host, references selection, revokes URLs on replace and destroy", async () => {
    const create = vi
        .fn()
        .mockReturnValueOnce("blob:one")
        .mockReturnValueOnce("blob:two"),
      revoke = vi.fn();
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke });
    const { root, onReference, load } = start([
      { x: 0, y: 0, width: 100, height: 100, asset_id: "a" } as typeof text,
    ]);
    await act(() => Promise.resolve());
    expect(load).toHaveBeenCalledWith("a");
    expect(root.querySelector("img")!.src).toBe("blob:one");
    pointer(root.querySelector(".node")!, "pointerdown", 0, 0);
    click(
      [...root.querySelectorAll("button")].find(
        (e) => e.textContent === "Use as reference",
      )!,
    );
    expect(onReference).toHaveBeenCalledWith("a");
    act(() =>
      instance!.setNodes([
        { x: 0, y: 0, width: 100, height: 100, asset_id: "b" },
      ]),
    );
    await act(() => Promise.resolve());
    expect(revoke).toHaveBeenCalledWith("blob:one");
    act(() => instance!.destroy());
    expect(revoke).toHaveBeenCalledWith("blob:two");
  });
  it("edits plain text without interpreting HTML", () => {
    const { root, onChange } = start();
    act(() =>
      root
        .querySelector(".node")!
        .dispatchEvent(new MouseEvent("dblclick", { bubbles: true })),
    );
    const input = root.querySelector("textarea")!;
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLTextAreaElement.prototype,
        "value",
      )!.set!.call(input, "<b>safe</b>");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(onChange.mock.lastCall![0][0].text).toBe("<b>safe</b>");
    act(() =>
      input.dispatchEvent(
        new KeyboardEvent("keydown", { key: "Escape", bubbles: true }),
      ),
    );
    expect(root.querySelector(".content")!.textContent).toBe("<b>safe</b>");
    expect(root.querySelector("b")).toBeNull();
  });
  it("reports unsupported media without allocating a URL or retrying", async () => {
    const create = vi.fn();
    Object.assign(URL, { createObjectURL: create });
    const load = vi
      .fn()
      .mockResolvedValue(new Blob(["<svg/>"], { type: "image/svg+xml" }));
    const { root } = start(
      [{ x: 0, y: 0, width: 1, height: 1, asset_id: "svg" } as typeof text],
      "zh",
      load,
    );
    await act(() => Promise.resolve());
    expect(root.querySelector("[role=alert]")!.textContent).toBe(
      "媒体加载失败",
    );
    expect(load).toHaveBeenCalledTimes(1);
    expect(create).not.toHaveBeenCalled();
  });
  it("does not allocate URLs when host load finishes after destroy", async () => {
    const create = vi.fn();
    Object.assign(URL, { createObjectURL: create });
    let resolve!: (blob: Blob) => void;
    const load = vi.fn(
      () =>
        new Promise<Blob>((r) => {
          resolve = r;
        }),
    );
    start(
      [{ x: 0, y: 0, width: 1, height: 1, asset_id: "late" } as typeof text],
      "en",
      load,
    );
    act(() => instance!.destroy());
    await act(async () => resolve(new Blob(["x"], { type: "image/png" })));
    expect(create).not.toHaveBeenCalled();
  });
});
