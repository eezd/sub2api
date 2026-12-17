import { unzipSync, strFromU8 } from "fflate";
import { validateNodes, type CanvasNode } from "./types";
const fail = (): never => {
  throw new Error(
    "UNSUPPORTED_PROJECT: only lossless plain-text v4 works.zip projects are supported / 仅支持无损纯文字 v4 项目包",
  );
};
function record(v: unknown): Record<string, unknown> {
  if (!v || typeof v !== "object" || Array.isArray(v)) return fail();
  return v as Record<string, unknown>;
}
function keys(
  v: Record<string, unknown>,
  required: string[],
  optional: string[] = [],
) {
  if (
    required.some((k) => !(k in v)) ||
    Object.keys(v).some((k) => !required.includes(k) && !optional.includes(k))
  )
    fail();
}
function empty(v: unknown) {
  if (!Array.isArray(v) || v.length) fail();
}
function string(v: unknown) {
  if (typeof v !== "string") return fail();
  return v;
}
export async function parseProject(
  file: File,
): Promise<{ name: string; nodes: CanvasNode[] }> {
  if (file.size > 2_000_000) fail();
  const seen = new Set<string>();
  const zip = unzipSync(new Uint8Array(await file.arrayBuffer()), {
    filter: (f) => {
      if (
        seen.has(f.name) ||
        f.name !== "works.json" ||
        f.originalSize > 2_000_000
      )
        fail();
      seen.add(f.name);
      return true;
    },
  });
  if (seen.size !== 1 || !zip["works.json"]) fail();
  const root = record(JSON.parse(strFromU8(zip["works.json"])));
  keys(root, ["app", "version", "entries", "files"]);
  if (
    root.app !== "infinite-canvas" ||
    root.version !== 4 ||
    !Array.isArray(root.entries) ||
    root.entries.length !== 1
  )
    fail();
  empty(root.files);
  const entry = record((root.entries as unknown[])[0]);
  keys(entry, ["kind", "document", "threads", "preferences", "activeThreadId"]);
  if (entry.kind !== "canvas" || entry.activeThreadId !== null) fail();
  empty(entry.threads);
  const pref = record(entry.preferences);
  keys(pref, ["viewport", "backgroundMode", "showImageInfo"]);
  const view = record(pref.viewport);
  keys(view, ["x", "y", "k"]);
  if (
    ![view.x, view.y, view.k].every(
      (v) => typeof v === "number" && Number.isFinite(v),
    ) ||
    Number(view.k) <= 0 ||
    !["dots", "lines", "blank"].includes(String(pref.backgroundMode)) ||
    typeof pref.showImageInfo !== "boolean"
  )
    fail();
  const doc = record(entry.document);
  keys(
    doc,
    [
      "schemaVersion",
      "id",
      "title",
      "createdAt",
      "updatedAt",
      "nodes",
      "connections",
    ],
    ["pluginDomains"],
  );
  if (
    doc.schemaVersion !== 1 ||
    !string(doc.id) ||
    !string(doc.createdAt) ||
    !string(doc.updatedAt)
  )
    fail();
  const name = string(doc.title);
  if (name.length > 100) fail();
  empty(doc.connections);
  if (doc.pluginDomains !== undefined) empty(doc.pluginDomains);
  if (!Array.isArray(doc.nodes) || doc.nodes.length > 500) fail();
  const ids = new Set<string>();
  const nodes = (doc.nodes as unknown[]).map((value) => {
    const n = record(value);
    keys(
      n,
      ["id", "type", "title", "position", "width", "height"],
      ["metadata"],
    );
    const id = string(n.id);
    if (
      !id ||
      ids.has(id) ||
      n.type !== "text" ||
      !["", "文本"].includes(string(n.title))
    )
      fail();
    ids.add(id);
    const pos = record(n.position);
    keys(pos, ["x", "y"]);
    const meta = record(n.metadata);
    keys(meta, ["content"], ["status", "fontSize"]);
    if (
      (meta.status !== undefined && meta.status !== "idle") ||
      (meta.fontSize !== undefined && meta.fontSize !== 14)
    )
      fail();
    return {
      x: pos.x,
      y: pos.y,
      width: n.width,
      height: n.height,
      text: string(meta.content),
    } as CanvasNode;
  });
  return { name, nodes: validateNodes(nodes) };
}
