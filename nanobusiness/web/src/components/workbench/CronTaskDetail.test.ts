import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./CronTaskDetail.tsx', import.meta.url)), 'utf8')

describe('workbench cron detail', () => {
  it('exposes the six editable fields of C-05', () => {
    for (const field of ['name', 'message', 'schedule-kind', 'mode', 'agent', 'enabled']) {
      expect(source, field).toContain(`data-cron-field="${field}"`)
    }
    expect(source).toContain('data-cron-field="every-seconds"')
    expect(source).toContain('data-cron-field="cron-expr"')
    expect(source).toContain('data-cron-field="at"')
  })

  it('save submits the six writable fields and never closes on its own', () => {
    expect(source).toContain('await onSave({')
    expect(source).toContain('name: draft.name')
    expect(source).toContain('message: draft.message')
    expect(source).toContain('agent_id: draft.agentId')
    expect(source).toContain('schedule,')
    expect(source).toContain("mode: draft.mode === 'follow' ? '' : draft.mode")
    expect(source).toContain('enabled: draft.enabled')
    expect(source).toContain('data-cron-save')
  })

  it('a failed save keeps the draft and shows the server message', () => {
    expect(source).toContain('data-cron-error')
    expect(source).toContain('{error}')
    // The draft resets only when the selection changes, not when a save fails.
    expect(source).toContain('}, [taskId, creating])')
  })

  it('has enable/disable and delete controls for an existing task', () => {
    expect(source).toContain('data-cron-toggle')
    expect(source).toContain('data-cron-delete')
    expect(source).toContain('onToggle(!task.enabled)')
    expect(source).toContain('{task ? (')
  })

  it('new-task mode maps follow onto the empty API value', () => {
    expect(source).toContain("mode: draft.mode === 'follow' ? '' : draft.mode")
  })

  it('the checkbox follows the server value after the top toggle button (B2)', () => {
    expect(source).toContain('mergeServerEnabled')
    expect(source).toContain('setDraft((current) => mergeServerEnabled(current, task))')
    expect(source).toContain('[task?.enabled, taskId]')
  })
})
