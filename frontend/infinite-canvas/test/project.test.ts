import { describe, it, expect } from "vitest";
import { zipSync, strToU8 } from "fflate";
import { parseProject } from "../src/project";
import { validateNodes } from "../src/types";
function fixture() {
  return {
    app: "infinite-canvas",
    version: 4,
    entries: [
      {
        kind: "canvas",
        document: {
          schemaVersion: 1,
          id: "project-1",
          title: "测试项目",
          createdAt: "2026-01-01",
          updatedAt: "2026-01-01",
          nodes: [
            {
              id: "text-1",
              type: "text",
              title: "文本",
              position: { x: -10, y: 15 },
              width: 340,
              height: 240,
              metadata: {
                content: "hello\n你好",
                status: "idle",
                fontSize: 14,
              },
            },
          ],
          connections: [],
        },
        threads: [],
        preferences: {
          viewport: { x: 0, y: 0, k: 1 },
          backgroundMode: "dots",
          showImageInfo: true,
        },
        activeThreadId: null,
      },
    ],
    files: [],
  };
}
function file(value: unknown, extra: Record<string, Uint8Array> = {}) {
  return new File(
    [zipSync({ "works.json": strToU8(JSON.stringify(value)), ...extra })],
    "project.zip",
  );
}
describe("fixed upstream v4 plain text archives", () => {
  it("imports actual default text node shape", async () =>
    expect(await parseProject(file(fixture()))).toEqual({
      name: "测试项目",
      nodes: [{ x: -10, y: 15, width: 340, height: 240, text: "hello\n你好" }],
    }));
  it.each([
    "version",
    "media",
    "metadata",
    "connections",
    "threads",
    "plugins",
    "name",
    "nodes",
    "extras",
    "title",
    "font",
  ])("rejects %s without dropping data", async (kind) => {
    const f = fixture();
    const d = f.entries[0].document;
    switch (kind) {
      case "version":
        f.version = 3;
        break;
      case "media":
        d.nodes[0].type = "image";
        break;
      case "metadata":
        Object.assign(d.nodes[0].metadata, {
          references: [{ url: "https://example.test/x" }],
        });
        break;
      case "connections":
        (d.connections as unknown[]).push({ id: "c" });
        break;
      case "threads":
        (f.entries[0].threads as unknown[]).push({ id: "t" });
        break;
      case "plugins":
        Object.assign(d, { pluginDomains: [{}] });
        break;
      case "name":
        d.title = "a".repeat(101);
        break;
      case "nodes":
        d.nodes = Array.from({ length: 501 }, () => d.nodes[0]);
        break;
      case "title":
        d.nodes[0].title = "custom title";
        break;
      case "font":
        d.nodes[0].metadata.fontSize = 32;
        break;
    }
    await expect(
      parseProject(
        file(f, kind === "extras" ? { "files/0": new Uint8Array([0]) } : {}),
      ),
    ).rejects.toThrow();
  });
  it("rejects arbitrary JSON and unknown ZIP", async () => {
    await expect(parseProject(new File(["{}"], "x.json"))).rejects.toThrow();
    await expect(
      parseProject(
        new File([zipSync({ "project.json": strToU8("{}") })], "x.zip"),
      ),
    ).rejects.toThrow();
  });
  it("enforces input bounds and node union", () => {
    expect(() =>
      validateNodes([
        { x: 0, y: 0, width: 1, height: 1, text: "", asset_id: "x" },
      ]),
    ).toThrow();
    expect(() =>
      validateNodes([{ x: NaN, y: 0, width: 1, height: 1, text: "" }]),
    ).toThrow();
    expect(() =>
      validateNodes([{ x: 0, y: 0, width: 0, height: 1, text: "" }]),
    ).toThrow();
    expect(() =>
      validateNodes(
        Array.from({ length: 501 }, () => ({
          x: 0,
          y: 0,
          width: 1,
          height: 1,
          text: "",
        })),
      ),
    ).toThrow();
  });
});
