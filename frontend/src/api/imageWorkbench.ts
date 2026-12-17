import { apiClient } from './client'

export type CanvasNode = { x: number; y: number; width: number; height: number } & ({ text: string; asset_id?: never } | { asset_id: string; text?: never })
export interface WorkbenchCanvas { id: string; revision: number; name: string; nodes?: CanvasNode[]; updated_at?: string }
export interface CanvasQuota { user_id: number; email: string; used_bytes: number; reserved_bytes: number; storage_bytes: number }
export type WorkbenchProtocol = 'images' | 'gemini'
export type JobStatus = 'running' | 'complete' | 'partial' | 'failed' | 'cancelled' | 'interrupted'
export interface WorkbenchInput {
  request_id: string
  api_key_id: number
  protocol: WorkbenchProtocol
  model: string
  prompt: string
  count: number
  size: string
  quality: string
  aspect_ratio: string
  image_size: string
  reference_ids: string[]
}
export interface WorkbenchAsset { id: string; filename: string; mime_type: string; size: number; width: number; height: number; draft: boolean }
export interface WorkbenchItem { position: number; status: 'pending' | 'complete' | 'failed' | 'cancelled' | 'interrupted'; asset_id: string | null; error: string; duration_ms: number }
export interface WorkbenchJob { id: string; api_key_id: number | null; input: WorkbenchInput; status: JobStatus; deleting: boolean; created_at: string; updated_at: string; items: WorkbenchItem[]; assets: WorkbenchAsset[] }
export interface WorkbenchLimits { used_bytes: number; reserved_bytes: number; storage_bytes: number; file_bytes: number; request_bytes: number; item_reservation_bytes: number }
export interface WorkbenchModels { ids: string[]; protocol: WorkbenchProtocol; native_gemini_available: boolean }
const root = '/image-workbench'

export const imageWorkbenchAPI = {
  async keys() { return (await apiClient.get<{ id: number; name: string }[]>(`${root}/keys`)).data },
  async canvases(page = 1) { return (await apiClient.get<WorkbenchCanvas[]>(`${root}/canvases`, { params: { page } })).data },
  async canvas(id: string) { return (await apiClient.get<WorkbenchCanvas>(`${root}/canvases/${encodeURIComponent(id)}`)).data },
  async createCanvas(input: { name: string; nodes: CanvasNode[] }) { return (await apiClient.post<WorkbenchCanvas>(`${root}/canvases`, input)).data },
  async saveCanvas(canvas: WorkbenchCanvas) { return (await apiClient.put<WorkbenchCanvas>(`${root}/canvases/${encodeURIComponent(canvas.id)}`, { name: canvas.name, nodes: canvas.nodes, revision: canvas.revision })).data },
  async deleteCanvas(id: string, revision: number) { await apiClient.delete(`${root}/canvases/${encodeURIComponent(id)}`, { params: { revision } }) },
  async assetInfo(id: string) { return (await apiClient.get<WorkbenchAsset>(`${root}/assets/${encodeURIComponent(id)}/info`)).data },
  async limits() { return (await apiClient.get<WorkbenchLimits>(`${root}/limits`)).data },
  async models(key: number, protocol?: WorkbenchProtocol, signal?: AbortSignal) { return (await apiClient.get<WorkbenchModels>(`${root}/models`, { params: { api_key_id: key, protocol }, signal })).data },
  async list(page = 1) { return (await apiClient.get<WorkbenchJob[]>(`${root}/tasks`, { params: { page } })).data },
  async get(id: string) { return (await apiClient.get<WorkbenchJob>(`${root}/tasks/${id}`)).data },
  async submit(input: WorkbenchInput) { return (await apiClient.post<{ job: WorkbenchJob; existing: boolean }>(`${root}/tasks`, input)).data },
  async cancel(id: string) { await apiClient.post(`${root}/tasks/${id}/cancel`) },
  async remove(id: string) { await apiClient.delete(`${root}/tasks/${id}`) },
  async drafts() { return (await apiClient.get<WorkbenchAsset[]>(`${root}/assets`)).data },
  async upload(file: File) {
    const data = new FormData(); data.append('file', file)
    return (await apiClient.post<WorkbenchAsset>(`${root}/assets`, data, { headers: { 'Content-Type': undefined }, timeout: 120_000 })).data
  },
  async download(id: string) { return (await apiClient.get<Blob>(`${root}/assets/${id}`, { responseType: 'blob', timeout: 120_000 })).data },
  async removeAsset(id: string) { await apiClient.delete(`${root}/assets/${id}`) }
}

export const canvasQuotasAPI = {
  async list(page = 1, search = '') { return (await apiClient.get<{ items: CanvasQuota[]; total: number }>('/admin/canvas-quotas', { params: { page, search } })).data },
  async update(id: number, storage_bytes: number) { await apiClient.put(`/admin/canvas-quotas/${id}`, { storage_bytes }) }
}
