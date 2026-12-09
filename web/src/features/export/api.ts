import { api } from '@/lib/http-client'
import type {
  ExportDownloadResponse,
  ExportFilters,
  ExportTask,
  ListExportTasksParams,
  ListExportTasksResponse,
} from './types'

export const exportApi = {
  createLogExport: (filters: ExportFilters) =>
    api.post<{ success: boolean; message: string; data: ExportTask }>(
      '/api/export/logs',
      filters,
    ),

  listExportTasks: (params: ListExportTasksParams) =>
    api.get<{ success: boolean; message: string; data: ListExportTasksResponse }>(
      '/api/export/tasks',
      { params },
    ),

  getExportTask: (id: number) =>
    api.get<{ success: boolean; message: string; data: ExportTask }>(
      `/api/export/tasks/${id}`,
    ),

  getDownloadUrl: (id: number) =>
    api.get<{ success: boolean; message: string; data: ExportDownloadResponse }>(
      `/api/export/tasks/${id}/download`,
    ),

  deleteExportTask: (id: number) =>
    api.delete<{ success: boolean; message: string }>(`/api/export/tasks/${id}`),
}
