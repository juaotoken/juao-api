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
import { Download } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useCreateLogExport } from '@/features/export/hooks/use-export-tasks'
import { convertToExportFilters } from '@/features/export/lib/convert-filters'
import type { CommonLogFilters } from '@/features/usage-logs/types'
import { handleServerError } from '@/lib/handle-server-error'

interface ExportLogsButtonProps {
  filters: CommonLogFilters
  logType: string
  disabled?: boolean
}

export function ExportLogsButton(props: ExportLogsButtonProps) {
  const { t } = useTranslation()
  const createExport = useCreateLogExport()

  const handleExport = () => {
    const exportFilters = convertToExportFilters(props.filters, props.logType)
    createExport.mutate(exportFilters, {
      onSuccess: () => {
        toast.success(t('Export task submitted, please check the download center'))
      },
      onError: (error) => {
        handleServerError(error, t('Failed to create export task'))
      },
    })
  }

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant='outline'
            size='sm'
            onClick={handleExport}
            disabled={props.disabled || createExport.isPending}
          />
        }
      >
        <Download className='size-4' />
        <span className='hidden sm:inline'>{t('Export')}</span>
      </TooltipTrigger>
      <TooltipContent side='bottom'>
        {t('Export logs to download center')}
      </TooltipContent>
    </Tooltip>
  )
}
