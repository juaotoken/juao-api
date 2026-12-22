export interface ExportTask {
  id: number
  task_id: string
  user_id: number
  type: string
  filters: string
  file_name: string
  file_size: number
  status: 'pending' | 'running' | 'success' | 'failed' | 'expired'
  progress: number
  error_msg: string
  created_at: number
  updated_at: number
  expire_at: number
}

export type ExportStatus = ExportTask['status']

export interface ExportFilters {
  log_type: number
  start_timestamp: number
  end_timestamp: number
  model_name?: string
  token_name?: string
  group?: string
  request_id?: string
  upstream_request_id?: string
  quota_filter?: string
  output_filter?: string
  ip?: string
  user_agent?: string
}

export interface ListExportTasksParams {
  page: number
  page_size: number
  status?: string
  start_time?: number
  end_time?: number
}

export interface ListExportTasksResponse {
  items: ExportTask[]
  total: number
  page: number
  size: number
}

export interface ExportDownloadResponse {
  url: string
  file_name: string
}
