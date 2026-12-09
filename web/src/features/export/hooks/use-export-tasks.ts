import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { exportApi } from '../api'
import type { ExportFilters, ExportTask, ListExportTasksParams } from '../types'
import { POLLING_INTERVAL_MS, STALE_TIME_MS } from '../constants'

const exportTasksQueryKey = (params: ListExportTasksParams) =>
  ['export-tasks', params] as const

export function useExportTasks(params: ListExportTasksParams) {
  return useQuery({
    queryKey: exportTasksQueryKey(params),
    queryFn: async () => {
      const response = await exportApi.listExportTasks(params)
      if (!response.data.success) {
        throw new Error(response.data.message || 'Failed to list export tasks')
      }
      return response.data.data
    },
    staleTime: STALE_TIME_MS,
    refetchInterval: (query) => {
      const data = query.state.data
      if (!data) return false
      // 只有存在进行中的任务时才轮询，任务全部结束后自动停止。
      const hasActiveTask = data.items.some(
        (task: ExportTask) =>
          task.status === 'pending' || task.status === 'running',
      )
      return hasActiveTask ? POLLING_INTERVAL_MS : false
    },
  })
}

export function useCreateLogExport() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (filters: ExportFilters) => {
      const response = await exportApi.createLogExport(filters)
      if (!response.data.success) {
        throw new Error(response.data.message || 'Failed to create export task')
      }
      return response.data.data
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['export-tasks'] })
    },
  })
}

export function useDownloadExportTask() {
  const mutation = useMutation({
    mutationFn: async (id: number) => {
      const response = await exportApi.getDownloadUrl(id)
      if (!response.data.success) {
        throw new Error(response.data.message || 'Failed to get download link')
      }
      return response.data.data
    },
    // 先取短时有效的签名链接再打开，下载地址不落库、不长期暴露。
    onSuccess: (data) => {
      window.open(data.url, '_blank')
    },
  })
  return mutation
}

export function useDeleteExportTask() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (id: number) => {
      const response = await exportApi.deleteExportTask(id)
      if (!response.data.success) {
        throw new Error(response.data.message || 'Failed to delete export task')
      }
      return response.data
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['export-tasks'] })
    },
  })
}
