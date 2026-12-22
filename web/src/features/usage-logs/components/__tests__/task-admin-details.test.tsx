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
import { render, screen } from '@testing-library/react'
import { describe, expect, test } from 'vitest'

import type { TaskLog } from '../../types'
import { TaskDetailsDialog } from '../dialogs/task-details-dialog'

const log: TaskLog = {
  id: 1,
  user_id: 7,
  platform: '500',
  task_id: 'task_1',
  action: 'text_to_video',
  channel_id: 3,
  group: 'default',
  quota: 100,
  submit_time: 1,
  status: 'SUCCESS',
  admin_info: {
    prompt: 'a cat on the grass',
    video_url: 'https://video.example/a.mp4',
  },
}

function renderDialog(isAdmin: boolean): void {
  render(
    <TaskDetailsDialog
      log={log}
      isAdmin={isAdmin}
      isRoot={false}
      open
      onOpenChange={() => undefined}
    />
  )
}

describe('video task details', () => {
  test('administrators see the prompt and a link to the video', () => {
    renderDialog(true)
    expect(screen.getByText('a cat on the grass')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'https://video.example/a.mp4' })
    ).toHaveAttribute('href', 'https://video.example/a.mp4')
  })

  test('a regular user sees neither', () => {
    renderDialog(false)
    expect(screen.queryByText('a cat on the grass')).not.toBeInTheDocument()
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })
})
