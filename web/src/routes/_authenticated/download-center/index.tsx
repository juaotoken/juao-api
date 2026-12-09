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
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { DownloadCenter } from '@/features/export/components/download-center'

const downloadCenterSearchSchema = z.object({
  page: z.number().int().positive().optional().catch(1),
  // 状态过滤：pending / running / success / failed / expired，空表示全部。
  status: z.string().optional().catch(undefined),
  // 创建时间范围（毫秒时间戳，与路由 search 参数保持一致）。
  startTime: z.number().optional().catch(undefined),
  endTime: z.number().optional().catch(undefined),
})

export const Route = createFileRoute('/_authenticated/download-center/')({
  validateSearch: (search) => downloadCenterSearchSchema.parse(search),
  component: DownloadCenter,
})
