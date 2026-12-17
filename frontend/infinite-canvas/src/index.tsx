import { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { flushSync } from "react-dom";
import { InfiniteCanvas, type ViewportTransform } from "./infinite-canvas";
import { validateNodes, type CanvasNode, type CanvasOptions } from "./types";
export type { CanvasNode, CanvasOptions } from "./types";
export { parseProject } from "./project";
const css = `:host{display:block;height:100%;min-height:320px;contain:content;color:#20232b;font:14px system-ui}*{box-sizing:border-box}button,textarea{font:inherit}button{background:white;color:#20232b;border:1px solid #c9cdd5;border-radius:6px;padding:7px;cursor:pointer}button:disabled{opacity:.5;cursor:default}.app{height:100%;position:relative;display:flex;flex-direction:column}.bar{display:flex;gap:6px;padding:8px;align-items:center;background:#fff;flex-wrap:wrap}.surface{position:relative;flex:1;width:100%;height:100%;overflow:hidden;user-select:none;touch-action:none;outline:none}.world{position:absolute;transform-origin:top left}.grid{position:absolute;inset:0;pointer-events:none;opacity:.4}.node{position:absolute;background:white;border:1px solid #b8bdc7;border-radius:6px;overflow:visible}.node.selected{outline:2px solid #4f46e5}.content{width:100%;height:100%;overflow:hidden;white-space:pre-wrap;overflow-wrap:anywhere;padding:10px}.node img{width:100%;height:100%;object-fit:contain;pointer-events:none}.node textarea{width:100%;height:100%;resize:none;border:0;padding:10px;background:white;color:#20232b;user-select:text}.resize{position:absolute;right:-6px;bottom:-6px;width:14px;height:14px;padding:0;background:#4f46e5;cursor:nwse-resize}.status{padding:10px;color:#b91c1c}small{color:#626875}`;
function Image({
  id,
  load,
  error,
}: {
  id: string;
  load: CanvasOptions["load"];
  error: string;
}) {
  const [url, setUrl] = useState("");
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    let owned = "";
    setUrl("");
    setFailed(false);
    void load(id)
      .then((blob) => {
        if (!active) return;
        if (
          ![
            "image/png",
            "image/jpeg",
            "image/webp",
            "image/gif",
            "image/avif",
          ].includes(blob.type)
        )
          throw new Error("UNSUPPORTED_MEDIA");
        owned = URL.createObjectURL(blob);
        setUrl(owned);
      })
      .catch(() => {
        if (active) setFailed(true);
      });
    return () => {
      active = false;
      if (owned) URL.revokeObjectURL(owned);
    };
  }, [id, load]);
  return failed ? (
    <div className="status" role="alert">
      {error}
    </div>
  ) : url ? (
    <img src={url} draggable={false} onError={() => setFailed(true)} />
  ) : (
    <span aria-busy="true">…</span>
  );
}
function App({
  options,
  nodes,
  onReady,
}: {
  options: CanvasOptions;
  nodes: CanvasNode[];
  onReady: (set: (n: CanvasNode[]) => void) => void;
}) {
  const [items, setItems] = useState(nodes);
  const [selected, select] = useState<number | null>(null);
  const [editing, edit] = useState<number | null>(null);
  const [view, setView] = useState<ViewportTransform>({ x: 40, y: 40, k: 1 });
  const ref = useRef<HTMLDivElement>(null);
  const drag = useRef<{
    index: number;
    startX: number;
    startY: number;
    node: CanvasNode;
    resize: boolean;
  } | null>(null);
  const zh = options.locale.startsWith("zh");
  const t = zh
    ? {
        add: "添加文字",
        del: "删除",
        reference: "用作参考图",
        pan: "拖动空白平移 · 滚轮缩放 · 双击编辑文字",
        error: "媒体加载失败",
        text: "文字",
        edit: "编辑文字",
      }
    : {
        add: "Add text",
        del: "Delete",
        reference: "Use as reference",
        pan: "Drag background to pan · Wheel to zoom · Double-click text to edit",
        error: "Media failed to load",
        text: "Text",
        edit: "Edit text",
      };
  const publish = (next: CanvasNode[]) => {
    const valid = validateNodes(next);
    setItems(valid);
    options.onChange(valid.map((n) => ({ ...n })));
  };
  useEffect(
    () =>
      onReady((next) => {
        drag.current = null;
        setItems(next);
        select(null);
        edit(null);
      }),
    [onReady],
  );
  function begin(e: React.PointerEvent, index: number, resize = false) {
    if (e.button !== 0) return;
    e.stopPropagation();
    e.preventDefault();
    edit(null);
    select(index);
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = {
      index,
      startX: e.clientX,
      startY: e.clientY,
      node: { ...items[index] },
      resize,
    };
  }
  function move(e: React.PointerEvent) {
    const d = drag.current;
    if (!d) return;
    const dx = (e.clientX - d.startX) / view.k,
      dy = (e.clientY - d.startY) / view.k;
    const next = items.map((n, i) =>
      i !== d.index
        ? n
        : d.resize
          ? {
              ...d.node,
              width: Math.max(20, d.node.width + dx),
              height: Math.max(20, d.node.height + dy),
            }
          : { ...d.node, x: d.node.x + dx, y: d.node.y + dy },
    );
    publish(next);
  }
  return (
    <div
      className="app"
      onPointerMove={move}
      onPointerUp={() => {
        drag.current = null;
      }}
      onPointerCancel={() => {
        drag.current = null;
      }}
      onKeyDown={(e) => {
        if (e.key === "Delete" && selected !== null && editing === null) {
          publish(items.filter((_, i) => i !== selected));
          select(null);
        }
      }}
    >
      <div className="bar" data-canvas-no-zoom>
        <button
          disabled={items.length >= 500}
          onClick={() => {
            const r = ref.current?.getBoundingClientRect();
            publish([
              ...items,
              {
                x: ((r?.width ?? 600) / 2 - view.x) / view.k,
                y: ((r?.height ?? 400) / 2 - view.y) / view.k,
                width: 220,
                height: 140,
                text: t.text,
              },
            ]);
            select(items.length);
            edit(items.length);
          }}
        >
          {t.add}
        </button>
        <button
          disabled={selected === null}
          onClick={() => {
            publish(items.filter((_, i) => i !== selected));
            select(null);
            edit(null);
          }}
        >
          {t.del}
        </button>
        <button
          disabled={selected === null || items[selected]?.text === undefined}
          onClick={() => edit(selected)}
        >
          {t.edit}
        </button>
        <button
          disabled={selected === null || !items[selected]?.asset_id}
          onClick={() => {
            const id =
              selected === null ? undefined : items[selected]?.asset_id;
            if (id) options.onReference(id);
          }}
        >
          {t.reference}
        </button>
        <button onClick={() => setView({ x: 40, y: 40, k: 1 })}>
          {Math.round(view.k * 100)}%
        </button>
        <small>{t.pan}</small>
      </div>
      <InfiniteCanvas
        containerRef={ref}
        viewport={view}
        tool="pan"
        onViewportChange={setView}
        onCanvasDeselect={() => {
          select(null);
          edit(null);
        }}
      >
        {items.map((n, i) => (
          <div
            key={i}
            data-node-id={i}
            className={`node ${selected === i ? "selected" : ""}`}
            style={{ left: n.x, top: n.y, width: n.width, height: n.height }}
            onPointerDown={(e) => {
              if (editing !== i) begin(e, i);
              else e.stopPropagation();
            }}
            onDoubleClick={() => {
              if (n.text !== undefined) {
                select(i);
                edit(i);
              }
            }}
          >
            {n.asset_id ? (
              <Image id={n.asset_id} load={options.load} error={t.error} />
            ) : editing === i ? (
              <textarea
                data-canvas-no-zoom
                aria-label={t.edit}
                autoFocus
                value={n.text}
                onChange={(e) =>
                  publish(
                    items.map((item, j) =>
                      i === j ? { ...item, text: e.target.value } : item,
                    ),
                  )
                }
                onKeyDown={(e) => {
                  e.stopPropagation();
                  if (e.key === "Escape") edit(null);
                }}
              />
            ) : (
              <div className="content">{n.text}</div>
            )}
            {selected === i && (
              <button
                aria-label={zh ? "调整大小" : "Resize"}
                className="resize"
                onPointerDown={(e) => begin(e, i, true)}
              />
            )}
          </div>
        ))}
      </InfiniteCanvas>
    </div>
  );
}
export function mount(
  el: HTMLElement,
  options: CanvasOptions,
): { setNodes(nodes: CanvasNode[]): void; destroy(): void } {
  const initial = validateNodes(options.nodes);
  const container = document.createElement("div");
  container.style.height = "100%";
  const shadow = container.attachShadow({ mode: "open" });
  const style = document.createElement("style");
  style.textContent = css;
  const target = document.createElement("div");
  target.style.height = "100%";
  shadow.append(style, target);
  el.append(container);
  const root = createRoot(target);
  let update: ((n: CanvasNode[]) => void) | undefined;
  let destroyed = false;
  const ready = (setter: (n: CanvasNode[]) => void) => {
    update = setter;
  };
  flushSync(() =>
    root.render(<App options={options} nodes={initial} onReady={ready} />),
  );
  return {
    setNodes(nodes) {
      if (destroyed) throw new Error("CANVAS_DESTROYED");
      const next = validateNodes(nodes);
      flushSync(() => update?.(next));
    },
    destroy() {
      if (destroyed) return;
      destroyed = true;
      root.unmount();
      container.remove();
    },
  };
}
