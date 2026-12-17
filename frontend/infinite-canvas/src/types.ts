export type CanvasNode = {
  x: number;
  y: number;
  width: number;
  height: number;
  text?: string;
  asset_id?: string;
};
export type CanvasOptions = {
  nodes: CanvasNode[];
  onChange: (nodes: CanvasNode[]) => void;
  load: (id: string) => Promise<Blob>;
  onReference: (id: string) => void;
  locale: string;
};
export function validateNodes(nodes: CanvasNode[]): CanvasNode[] {
  if (!Array.isArray(nodes) || nodes.length > 500)
    throw new Error("INVALID_NODES");
  return nodes.map((n) => {
    if (
      !n ||
      Object.keys(n).some(
        (k) => !["x", "y", "width", "height", "text", "asset_id"].includes(k),
      ) ||
      ![n.x, n.y, n.width, n.height].every(Number.isFinite) ||
      n.width <= 0 ||
      n.height <= 0 ||
      (typeof n.text === "string") === (typeof n.asset_id === "string") ||
      ("text" in n && typeof n.text !== "string") ||
      ("asset_id" in n && (typeof n.asset_id !== "string" || !n.asset_id))
    )
      throw new Error("INVALID_NODES");
    return { ...n };
  });
}
