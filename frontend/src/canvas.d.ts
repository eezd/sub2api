declare module '@canvas' {
  type CanvasNode = import('@/api/imageWorkbench').CanvasNode
  export function mount(el: HTMLElement, options: {
    nodes: CanvasNode[]
    onChange: (nodes: CanvasNode[]) => void
    load: (id: string) => Promise<Blob>
    onReference: (id: string) => void
    locale: string
  }): { setNodes(nodes: CanvasNode[]): void; destroy(): void }
  export function parseProject(file: File): Promise<{ name: string; nodes: CanvasNode[] }>
}
