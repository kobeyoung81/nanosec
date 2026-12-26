import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./PartitionTabs.tsx', import.meta.url)), 'utf8')
const locate = (locale: string) =>
  JSON.parse(
    readFileSync(
      fileURLToPath(
        new URL('../../../../../nanoportal/web/src/i18n/locales/' + locale + '.json', import.meta.url),
      ),
      'utf8',
    ),
  )

describe('workbench partition tabs', () => {
  it('renders three tabs with the cron tab alongside todo and run', () => {
    expect(source).toContain("const TABS: Partition[] = ['todo', 'run', 'cron']")
    expect(source).toContain('data-partition={item}')
    expect(source).toContain('aria-selected={partition === item}')
    expect(source).toContain('onClick={() => onSwitch(item)}')
    expect(source).toContain('bu.panel.partition.${item}')
  })

  it('tabs keep order, compact size and a stable count slot', () => {
    expect(source).toContain('flex shrink-0 items-center gap-1')
    expect(source).toContain('px-1 text-xs')
    expect(source).toContain('min-w-[2ch]')
    expect(source).toContain("{count ?? ''}")
    expect(source).not.toContain('count !== undefined ? <span')
    expect(source).toContain('const count = counts[item]')
  })

  it('the cron label exists in both locales', () => {
    for (const locale of ['zh-CN', 'en']) {
      const tree = locate(locale)
      expect(tree.bu.panel.partition.cron, locale).toBeTruthy()
    }
    expect(locate('zh-CN').bu.panel.partition.cron).toBe('定时任务')
  })

  it('cronCount undefined renders an empty slot instead of a count number', () => {
    expect(source).toContain('cronCount?: number')
    expect(source).not.toContain('{cronCount}')
    expect(source).not.toContain('{counts[item]}')
  })

  it('three search placeholders are distinct', () => {
    const zh = locate('zh-CN').bu.panel
    const en = locate('en').bu.panel
    expect(new Set([zh.todo.search, zh.run.search, zh.cron.search]).size).toBe(3)
    expect(new Set([en.todo.search, en.run.search, en.cron.search]).size).toBe(3)
  })
})
