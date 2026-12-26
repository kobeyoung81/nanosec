import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./WorkbenchActions.tsx', import.meta.url)), 'utf8')
const locate = (locale: string) =>
  JSON.parse(
    readFileSync(
      fileURLToPath(
        new URL('../../../../../nanoportal/web/src/i18n/locales/' + locale + '.json', import.meta.url),
      ),
      'utf8',
    ),
  )

describe('workbench shared actions', () => {
  it('actions order is manage, plus, search', () => {
    expect(source).toContain('data-workbench-actions')
    expect(source).toContain('min-w-[136px] flex-1 items-center justify-end gap-1')
    expect(source.indexOf('data-manage')).toBeGreaterThan(-1)
    expect(source.indexOf('data-manage')).toBeLessThan(source.indexOf('data-workbench-new'))
    expect(source.indexOf('data-workbench-new')).toBeLessThan(source.indexOf('data-workbench-search'))
    expect(source).toContain('min-w-[64px] max-w-[240px] flex-1')
    expect((source.match(/data-workbench-search/g) ?? []).length).toBe(1)
  })

  it('manage is a named icon button shown only for the home unit', () => {
    expect(source).toContain('unit && unit.home')
    expect(source).toContain("aria-label={t('bu.panel.manage')}")
    expect(source).toContain("title={t('bu.panel.manage')}")
    expect(source).toContain('h-8 w-8 shrink-0')
    expect(source).toContain('aria-hidden="true"')
  })

  it('search placeholder follows the partition', () => {
    expect(source).toContain('bu.panel.todo.search')
    expect(source).toContain('bu.panel.run.search')
    expect(source).toContain('bu.panel.cron.search')
    expect(source).toContain('placeholder={t(placeholderKey)}')
    expect(source).toContain('aria-label={t(placeholderKey)}')
  })

  it('three search placeholders are distinct and name their object', () => {
    const zh = locate('zh-CN').bu.panel
    const en = locate('en').bu.panel
    const zhValues = [zh.todo.search, zh.run.search, zh.cron.search]
    const enValues = [en.todo.search, en.run.search, en.cron.search]
    expect(new Set(zhValues).size).toBe(3)
    expect(new Set(enValues).size).toBe(3)
    expect(zh.todo.search).toContain('待办')
    expect(zh.run.search).toContain('流程')
    expect(zh.cron.search).toContain('定时任务')
    expect(en.todo.search).toMatch(/backlog/i)
    expect(en.run.search).toMatch(/run/i)
    expect(en.cron.search).toMatch(/scheduled/i)
  })

  it('new button carries the partition action', () => {
    expect(source).toContain('data-workbench-new')
    expect(source).toContain('h-8 w-8')
    expect(source).toContain('bu.panel.todo.new')
    expect(source).toContain('bu.panel.start')
    expect(source).toContain('bu.cron.new')
    expect(source).toContain('aria-label={t(newKey)}')
    expect(source).toContain('title={t(newKey)}')
    expect(source).toContain('onClick={onNew}')
  })
})
