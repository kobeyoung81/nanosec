// The summary is read, never invented: every case here is a body an upstream
// author might actually write, and the answer is either the points under the
// heading or "absent". The numbers are literals on purpose — a test that reads
// DIGEST_MAX_ITEMS would pass even if the limit were dropped.

import { describe, expect, it } from 'vitest'
import { digestFor, digestTargets, digestKey, digestStore, digestView, assetViewsKey } from './assetDigest'

const text = (s: string) => ({ kind: 'text', text: s })

const lines = (...parts: string[]) => parts.join('\n')

function itemsOf(body: unknown): string[] {
  const digest = digestFor(body)
  return digest.state === 'present' ? digest.items : []
}

describe('digestFor', () => {
  const cases: { name: string; body: unknown; run: () => void }[] = [
    {
      name: 'P-01 reads the points under the heading',
      body: text(lines('# 需求', '', '正文。', '', '## 给下游的摘要', '', '- 甲', '- 乙', '- 丙', '')),
      run: () => {
        const digest = digestFor(text(lines('# 需求', '', '正文。', '', '## 给下游的摘要', '', '- 甲', '- 乙', '- 丙', '')))
        expect(digest).toEqual({ state: 'present', items: ['甲', '乙', '丙'] })
        expect(digest.state === 'present' && digest.items.length).toBe(3)
      },
    },
    {
      name: 'P-02 a body without the heading has no summary',
      body: text(lines('# 需求', '', '本轮摘要如下，本节没有摘要节。', '')),
      run: () => {
        expect(digestFor(text(lines('# 需求', '', '本轮摘要如下，本节没有摘要节。', '')))).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-03 shows at most five points',
      body: text(lines('## 给下游的摘要', '- 一', '- 二', '- 三', '- 四', '- 五', '- 第六条不该出现')),
      run: () => {
        const items = itemsOf(text(lines('## 给下游的摘要', '- 一', '- 二', '- 三', '- 四', '- 五', '- 第六条不该出现')))
        expect(items.length).toBe(5)
        expect(items).not.toContain('第六条不该出现')
      },
    },
    {
      name: 'P-04 one point stays one point',
      body: text(lines('## 给下游的摘要', '- 只有一条')),
      run: () => {
        const digest = digestFor(text(lines('## 给下游的摘要', '- 只有一条')))
        expect(digest).toEqual({ state: 'present', items: ['只有一条'] })
      },
    },
    {
      name: 'P-05 clips a long point at 200 code points plus an ellipsis',
      body: text(lines('## 给下游的摘要', `- ${'摘'.repeat(220)}`)),
      run: () => {
        const item = itemsOf(text(lines('## 给下游的摘要', `- ${'摘'.repeat(220)}`)))[0]
        expect(Array.from(item).length).toBe(201)
        expect(item.endsWith('…')).toBe(true)
        expect(Array.from(item).slice(0, 200).join('')).toBe('摘'.repeat(200))
      },
    },
    {
      name: 'P-06 a point of exactly 200 code points is left alone',
      body: text(lines('## 给下游的摘要', `- ${'摘'.repeat(200)}`)),
      run: () => {
        const item = itemsOf(text(lines('## 给下游的摘要', `- ${'摘'.repeat(200)}`)))[0]
        expect(Array.from(item).length).toBe(200)
        expect(item.includes('…')).toBe(false)
      },
    },
    {
      name: 'P-07 only the last summary section counts',
      body: text(lines(
        '## 给下游的摘要', '- 旧要点', '- 旧要点',
        '', '正文', '',
        '## 给下游的摘要', '- 新要点', '- 新要点', '- 新要点',
      )),
      run: () => {
        const items = itemsOf(text(lines(
          '## 给下游的摘要', '- 旧要点', '- 旧要点',
          '', '正文', '',
          '## 给下游的摘要', '- 新要点', '- 新要点', '- 新要点',
        )))
        expect(items.length).toBe(3)
        expect(items[0]).toBe('新要点')
        expect(items).not.toContain('旧要点')
      },
    },
    {
      name: 'P-08 an example inside a fenced block is not the summary',
      body: text(lines('# 需求', '', '```', '## 给下游的摘要', '- 甲', '```')),
      run: () => {
        expect(digestFor(text(lines('# 需求', '', '```', '## 给下游的摘要', '- 甲', '```')))).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-09 a numbered section heading is still the heading',
      body: text(lines('## 12 给下游的摘要', '- 甲', '- 乙', '- 丙')),
      run: () => {
        expect(itemsOf(text(lines('## 12 给下游的摘要', '- 甲', '- 乙', '- 丙')))).toEqual(['甲', '乙', '丙'])
      },
    },
    {
      name: 'P-10 a bold heading is still the heading',
      body: text(lines('**给下游的要点**', '- 甲', '- 乙', '- 丙')),
      run: () => {
        expect(itemsOf(text(lines('**给下游的要点**', '- 甲', '- 乙', '- 丙')))).toEqual(['甲', '乙', '丙'])
      },
    },
    {
      name: 'P-11 a parenthetical after the heading is allowed',
      body: text(lines('### 给下游的摘要（4 条）', '- 甲', '- 乙', '- 丙')),
      run: () => {
        expect(itemsOf(text(lines('### 给下游的摘要（4 条）', '- 甲', '- 乙', '- 丙')))).toEqual(['甲', '乙', '丙'])
      },
    },
    {
      name: 'P-12 a heading with nothing under it is absent',
      body: text(lines('# 需求', '', '## 给下游的摘要')),
      run: () => {
        expect(digestFor(text(lines('# 需求', '', '## 给下游的摘要')))).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-13 an empty or blank body is absent',
      body: text(''),
      run: () => {
        expect(digestFor(text(''))).toEqual({ state: 'absent' })
        expect(digestFor(text('   \n\t\n'))).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-14 a url never shows a summary, even with text in it',
      body: { kind: 'url', url: '/x', text: lines('## 给下游的摘要', '- 不该显示') },
      run: () => {
        expect(digestFor({ kind: 'url', url: '/x', text: lines('## 给下游的摘要', '- 不该显示') })).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-15 a repo never shows a summary, even with text in it',
      body: { kind: 'repo', url: 'git@example.com:x/y.git', text: lines('## 给下游的摘要', '- 不该显示') },
      run: () => {
        expect(digestFor({ kind: 'repo', url: 'git@example.com:x/y.git', text: lines('## 给下游的摘要', '- 不该显示') })).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-16 anything that is not an object with text is absent',
      body: undefined,
      run: () => {
        expect(digestFor(undefined)).toEqual({ state: 'absent' })
        expect(digestFor([])).toEqual({ state: 'absent' })
        expect(digestFor('text')).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-17 prose that mentions the phrase is not a heading',
      body: text(lines('# 需求', '', '本节给出给下游的摘要的写法。')),
      run: () => {
        expect(digestFor(text(lines('# 需求', '', '本节给出给下游的摘要的写法。')))).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-18 a heading followed by an explanation is prose',
      body: text(lines('给下游的摘要：本节说明为什么这样改。', '- 甲')),
      run: () => {
        expect(digestFor(text(lines('给下游的摘要：本节说明为什么这样改。', '- 甲')))).toEqual({ state: 'absent' })
      },
    },
    {
      name: 'P-19 the next heading ends the section',
      body: text(lines('## 给下游的摘要', '- 甲', '', '## 其它', '- 乙')),
      run: () => {
        expect(itemsOf(text(lines('## 给下游的摘要', '- 甲', '', '## 其它', '- 乙')))).toEqual(['甲'])
      },
    },
    {
      name: 'P-20 an indented continuation joins the point above it',
      body: text(lines('## 给下游的摘要', '- 甲', '  乙')),
      run: () => {
        expect(itemsOf(text(lines('## 给下游的摘要', '- 甲', '  乙')))).toEqual(['甲 乙'])
      },
    },
    {
      name: 'P-21 numbers and parenthesised numbers mark points too',
      body: text(lines('## 给下游的摘要', '1. 甲', '1) 乙', '（1） 丙')),
      run: () => {
        expect(itemsOf(text(lines('## 给下游的摘要', '1. 甲', '1) 乙', '（1） 丙')))).toEqual(['甲', '乙', '丙'])
      },
    },
    {
      name: 'P-22 whitespace inside a point is folded to one space',
      body: text(lines('## 给下游的摘要', '- 甲   乙\t丙')),
      run: () => {
        expect(itemsOf(text(lines('## 给下游的摘要', '- 甲   乙\t丙')))).toEqual(['甲 乙 丙'])
      },
    },
    {
      name: 'P-23 CRLF bodies read the same way',
      body: text('# 需求\r\n\r\n正文。\r\n\r\n## 给下游的摘要\r\n\r\n- 甲\r\n- 乙\r\n- 丙\r\n'),
      run: () => {
        expect(itemsOf(text('# 需求\r\n\r\n正文。\r\n\r\n## 给下游的摘要\r\n\r\n- 甲\r\n- 乙\r\n- 丙\r\n'))).toEqual(['甲', '乙', '丙'])
      },
    },
    {
      name: 'P-24 a plain paragraph line is one point',
      body: text(lines('## 给下游的摘要', '第一句是一条要点。', '第二句也是一条。')),
      run: () => {
        expect(itemsOf(text(lines('## 给下游的摘要', '第一句是一条要点。', '第二句也是一条。'))))
          .toEqual(['第一句是一条要点。', '第二句也是一条。'])
      },
    },
    {
      name: 'P-25 a fenced block inside the section contributes no points',
      body: text(lines('## 给下游的摘要', '- 甲', '```', '- 例子', '```', '- 乙')),
      run: () => {
        expect(itemsOf(text(lines('## 给下游的摘要', '- 甲', '```', '- 例子', '```', '- 乙'))))
          .toEqual(['甲', '乙'])
      },
    },
  ]

  for (const c of cases) {
    it(c.name, () => {
      c.run()
    })
  }
})

describe('digest state', () => {
  it('S-01 targets are the rows with a produced revision, once each', () => {
    expect(digestTargets([
      { asset: 'brief', latest: 2 },
      { asset: 'x', latest: 0 },
      { asset: 'brief', latest: 2 },
    ])).toEqual([{ asset: 'brief', revision: 2 }])
  })

  it('S-02 the key follows the revision and is empty without targets', () => {
    expect(digestKey([{ asset: 'brief', latest: 1 }])).toBe('brief@1')
    expect(digestKey([{ asset: 'brief', latest: 2 }])).toBe('brief@2')
    expect(digestKey([{ asset: 'brief', latest: 0 }])).toBe('')
  })

  it('S-03 the same task keeps the same store', () => {
    const first = digestStore('A', null)
    expect(digestStore('A', first)).toBe(first)
  })

  it('S-04 another task starts empty', () => {
    const first = digestStore('A', null)
    expect(digestStore('B', first)).toEqual({ taskId: 'B', byAsset: {} })
  })

  it('S-05 an asset without an answer is still loading', () => {
    const store = { taskId: 'A', byAsset: { brief: { state: 'absent' as const } } }
    expect(digestView(store, 'brief')).toEqual({ state: 'absent' })
    expect(digestView(store, 'review')).toBe('loading')
  })

  it('S-06 the views key covers writes as well as reads', () => {
    const reads = [{ asset: 'brief.md', latest: 2 }]
    const writes = [{ asset: 'gate-report', revision: 2 }]
    expect(assetViewsKey(reads, writes)).toBe(assetViewsKey(reads, writes))
    expect(assetViewsKey(reads, [{ asset: 'gate-report', revision: 3 }])).not.toBe(assetViewsKey(reads, writes))
  })
})
