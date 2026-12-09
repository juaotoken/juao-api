/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { Download, Info, Loader2, Trash2 } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import { handleServerError } from '@/lib/handle-server-error'
import { formatTimestampToDate } from '@/lib/format'

import {
  useDeleteExportTask,
  useDownloadExportTask,
  useExportTasks,
} from '../hooks/use-export-tasks'
import {
  EXPORT_STATUS,
  EXPORT_STATUS_LABEL_KEY,
  PAGE_SIZE,
  STATUS_FILTER_ALL,
  STATUS_FILTER_OPTIONS,
} from '../constants'
import type { ExportStatus, ExportTask } from '../types'

const route = getRouteApi('/_authenticated/download-center/')

const columnHelper = createColumnHelper<ExportTask>()

function StatusBadge(props: { status: ExportStatus }) {
  const { t } = useTranslation()
  const label = t(EXPORT_STATUS_LABEL_KEY[props.status])

  if (props.status === EXPORT_STATUS.RUNNING) {
    return (
      <Badge variant='secondary'>
        <Loader2 className='mr-1 size-3 animate-spin' />
        {label}
      </Badge>
    )
  }
  if (props.status === EXPORT_STATUS.SUCCESS) {
    return <Badge className='bg-green-600 text-white'>{label}</Badge>
  }
  if (props.status === EXPORT_STATUS.FAILED) {
    return <Badge variant='destructive'>{label}</Badge>
  }
  if (props.status === EXPORT_STATUS.EXPIRED) {
    return <Badge variant='outline'>{label}</Badge>
  }
  return <Badge variant='secondary'>{label}</Badge>
}

function formatFileSize(t: (key: string) => string, bytes: number): string {
  if (!bytes) return '-'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value.toFixed(unit === 0 ? 0 : 1)} ${t(units[unit])}`
}

export function DownloadCenter() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const searchParams = route.useSearch()
  const page = searchParams.page ?? 1
  const statusFilter: string = searchParams.status ?? STATUS_FILTER_ALL
  const startTime = searchParams.startTime
  const endTime = searchParams.endTime

  const { data: tasksData, isLoading } = useExportTasks({
    page,
    page_size: PAGE_SIZE,
    status: statusFilter === STATUS_FILTER_ALL ? undefined : statusFilter,
    // 路由里存毫秒，接口要秒；结束时间取到该分钟/秒的最后一刻。
    start_time: startTime ? Math.floor(startTime / 1000) : undefined,
    end_time: endTime ? Math.floor(endTime / 1000) : undefined,
  })
  const deleteTask = useDeleteExportTask()
  const downloadTask = useDownloadExportTask()

  const totalPages = tasksData ? Math.ceil(tasksData.total / PAGE_SIZE) : 0

  const applyFilters = (next: {
    status?: string
    start?: Date
    end?: Date
  }) => {
    const nextStatus = next.status !== undefined ? next.status : statusFilter
    navigate({
      to: '/download-center',
      search: {
        page: 1,
        status:
          nextStatus === STATUS_FILTER_ALL || nextStatus === ''
            ? undefined
            : nextStatus,
        startTime:
          next.start !== undefined ? next.start?.getTime() : startTime,
        endTime: next.end !== undefined ? next.end?.getTime() : endTime,
      },
    })
    queryClient.invalidateQueries({ queryKey: ['export-tasks'] })
  }

  const handleDownload = (task: ExportTask) => {
    downloadTask.mutate(task.id, {
      onError: (error) => {
        handleServerError(error, t('Failed to get download link'))
      },
    })
  }

  const handleDelete = (task: ExportTask) => {
    deleteTask.mutate(task.id, {
      onSuccess: () => {
        toast.success(t('Export task deleted'))
        queryClient.invalidateQueries({ queryKey: ['export-tasks'] })
      },
      onError: (error) => {
        handleServerError(error, t('Failed to delete export task'))
      },
    })
  }

  const columns = useMemo(
    () => [
      columnHelper.accessor('file_name', {
        header: () => t('File name'),
        cell: (info) => (
          <span className='font-mono text-xs'>{info.getValue()}</span>
        ),
      }),
      columnHelper.accessor('status', {
        header: () => t('Status'),
        cell: (info) => <StatusBadge status={info.getValue()} />,
      }),
      columnHelper.accessor('progress', {
        header: () => t('Progress'),
        cell: (info) => {
          const task = info.row.original
          if (task.status === EXPORT_STATUS.FAILED && task.error_msg) {
            return (
              <Tooltip>
                <TooltipTrigger
                  render={<span className='text-destructive text-xs' />}
                >
                  {t('Failed')}
                </TooltipTrigger>
                <TooltipContent className='max-w-sm'>
                  {task.error_msg}
                </TooltipContent>
              </Tooltip>
            )
          }
          if (
            task.status === EXPORT_STATUS.PENDING ||
            task.status === EXPORT_STATUS.RUNNING
          ) {
            return (
              <div className='flex items-center gap-2'>
                <Progress value={info.getValue()} className='w-24' />
                <span className='text-muted-foreground text-xs tabular-nums'>
                  {info.getValue()}%
                </span>
              </div>
            )
          }
          return <span className='text-muted-foreground text-xs'>-</span>
        },
      }),
      columnHelper.accessor('file_size', {
        header: () => t('File size'),
        cell: (info) => formatFileSize(t, info.getValue()),
      }),
      columnHelper.accessor('created_at', {
        header: () => t('Created At'),
        cell: (info) => formatTimestampToDate(info.getValue()),
      }),
      columnHelper.accessor('expire_at', {
        header: () => t('Expires At'),
        cell: (info) =>
          info.getValue() ? formatTimestampToDate(info.getValue()) : '-',
      }),
      columnHelper.display({
        id: 'actions',
        header: () => t('Actions'),
        cell: (info) => {
          const task = info.row.original
          const canDownload =
            task.status === EXPORT_STATUS.SUCCESS && task.expire_at > 0

          return (
            <div className='flex gap-1'>
              {canDownload && (
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <Button
                        variant='ghost'
                        size='icon'
                        aria-label={t('Download')}
                        disabled={downloadTask.isPending}
                        onClick={() => handleDownload(task)}
                      />
                    }
                  >
                    <Download className='size-4' />
                  </TooltipTrigger>
                  <TooltipContent>{t('Download')}</TooltipContent>
                </Tooltip>
              )}
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      variant='ghost'
                      size='icon'
                      aria-label={t('Delete')}
                      disabled={deleteTask.isPending}
                      onClick={() => handleDelete(task)}
                    />
                  }
                >
                  <Trash2 className='size-4' />
                </TooltipTrigger>
                <TooltipContent>{t('Delete')}</TooltipContent>
              </Tooltip>
            </div>
          )
        },
      }),
    ],
    // handleDownload / handleDelete 只依赖 mutation 实例，pending 变化时重建即可。
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [t, downloadTask.isPending, deleteTask.isPending]
  )

  const rows = tasksData?.items ?? []
  const table = useReactTable({
    data: rows,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })

  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>{t('Download Center')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-4'>
          <div className='text-muted-foreground flex items-start gap-2 rounded-lg border bg-muted/40 px-3 py-2 text-sm'>
            <Info className='mt-0.5 size-4 shrink-0' />
            <span>
              {t(
                'Usage logs can only be exported for the last month; earlier data has been archived'
              )}
            </span>
          </div>

          <div className='flex flex-wrap items-center gap-2'>
            <Select
              value={statusFilter}
              onValueChange={(value: string | null) =>
                applyFilters({ status: value ?? STATUS_FILTER_ALL })
              }
            >
              <SelectTrigger className='w-40'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={STATUS_FILTER_ALL}>{t('All')}</SelectItem>
                {STATUS_FILTER_OPTIONS.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {t(option.labelKey)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            <CompactDateTimeRangePicker
              start={startTime ? new Date(startTime) : undefined}
              end={endTime ? new Date(endTime) : undefined}
              onChange={({ start, end }) => applyFilters({ start, end })}
            />
          </div>

          <div className='rounded-lg border'>
            <Table>
              <TableHeader>
                {table.getHeaderGroups().map((headerGroup) => (
                  <TableRow key={headerGroup.id}>
                    {headerGroup.headers.map((header) => (
                      <TableHead key={header.id}>
                        {header.isPlaceholder
                          ? null
                          : flexRender(
                              header.column.columnDef.header,
                              header.getContext()
                            )}
                      </TableHead>
                    ))}
                  </TableRow>
                ))}
              </TableHeader>
              <TableBody>
                {isLoading && (
                  <TableRow>
                    <TableCell
                      colSpan={columns.length}
                      className='h-24 text-center'
                    >
                      <Loader2 className='mx-auto size-6 animate-spin' />
                    </TableCell>
                  </TableRow>
                )}
                {!isLoading && rows.length === 0 && (
                  <TableRow>
                    <TableCell
                      colSpan={columns.length}
                      className='text-muted-foreground h-24 text-center'
                    >
                      {t('No export tasks')}
                    </TableCell>
                  </TableRow>
                )}
                {!isLoading &&
                  table.getRowModel().rows.map((row) => (
                    <TableRow key={row.id}>
                      {row.getVisibleCells().map((cell) => (
                        <TableCell key={cell.id}>
                          {flexRender(
                            cell.column.columnDef.cell,
                            cell.getContext()
                          )}
                        </TableCell>
                      ))}
                    </TableRow>
                  ))}
              </TableBody>
            </Table>
          </div>

          {totalPages > 1 && (
            <div className='flex items-center justify-end gap-2'>
              <Button
                variant='outline'
                size='sm'
                disabled={page <= 1}
                onClick={() =>
                  navigate({
                    to: '/download-center',
                    search: { page: page - 1 },
                  })
                }
              >
                {t('Previous')}
              </Button>
              <span className='text-muted-foreground text-sm tabular-nums'>
                {page} / {totalPages}
              </span>
              <Button
                variant='outline'
                size='sm'
                disabled={page >= totalPages}
                onClick={() =>
                  navigate({
                    to: '/download-center',
                    search: { page: page + 1 },
                  })
                }
              >
                {t('Next')}
              </Button>
            </div>
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
