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
    expect(source).toContain('onClick={() => onSwitch(item)}')
    expect(source).toContain('bu.panel.partition.${item}')
  })

  it('the cron label exists in both locales', () => {
    for (const locale of ['zh-CN', 'en']) {
      const tree = locate(locale)
      expect(tree.bu.panel.partition.cron, locale).toBeTruthy()
    }
    expect(locate('zh-CN').bu.panel.partition.cron).toBe('定时任务')
  })

  it('cronCount undefined renders no count number', () => {
    expect(source).toContain('cronCount?: number')
    expect(source).toContain('count !== undefined ? <span')
    expect(source).not.toContain('{cronCount}')
    expect(source).not.toContain('{counts[item]}')
  })
})
