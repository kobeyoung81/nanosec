// The tree column is rendered for both the page and the workbench panel, and
// react-dom/server is the only DOM-free way this package can check real
// markup (there is no jsdom here). These checks pin the title row, the search
// drawer's closed/open shapes and the filter fallback.

import { describe, expect, it } from 'vitest'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { Node as TreeNode, Space } from '../api'
import { SidebarView, type SidebarViewProps } from './SidebarView'

const space: Space = {
  id: 's1',
  name: '我的空间',
  kind: 'team',
  visibility: 'private',
  role: 'owner',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
}

function node(id: string, title: string, position: number): TreeNode {
  return {
    id,
    space_id: 's1',
    parent_id: '',
    kind: 'document',
    title,
    position,
    artifact_id: `art-${id}`,
    created_by: 'u1',
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
  }
}

function props(overrides: Partial<SidebarViewProps> = {}): SidebarViewProps {
  return {
    zh: true,
    spaces: [space],
    spaceId: 's1',
    spaceName: '我的空间',
    nodes: [],
    nodeId: undefined,
    filter: '',
    setFilter: () => {},
    searchOpen: false,
    onToggleSearch: () => {},
    refresh: () => {},
    collapsed: new Set<string>(),
    toggleCollapsed: () => {},
    draggingID: null,
    drop: null,
    openNode: () => {},
    selectNode: () => {},
    beginPress: () => {},
    finishPress: () => {},
    openRowMenu: () => {},
    onNewSpace: () => {},
    navigate: () => {},
    onOpenSettings: () => {},
    onNewFolder: () => {},
    ...overrides,
  }
}

function markup(overrides: Partial<SidebarViewProps> = {}): string {
  return renderToStaticMarkup(createElement(SidebarView, props(overrides)))
}

function divCloseIndex(html: string, start: number): number {
  const tag = /<\/?div\b[^>]*>/g
  tag.lastIndex = start
  let depth = 0
  let match: RegExpExecArray | null
  while ((match = tag.exec(html))) {
    if (match[0].startsWith('</')) {
      depth -= 1
      if (depth === 0) return match.index
    } else if (!match[0].endsWith('/>')) {
      depth += 1
    }
  }
  return -1
}

function elementSpan(html: string, marker: string): { start: number; end: number } {
  const at = html.indexOf(marker)
  if (at < 0) return { start: -1, end: -1 }
  const open = html.lastIndexOf('<', at)
  const close = html.indexOf('>', at)
  if (open < 0 || close < 0) return { start: -1, end: -1 }
  return { start: open, end: divCloseIndex(html, open) + 1 }
}

function labels(html: string): string[] {
  return Array.from(html.matchAll(/<span class="nz-label"[^>]*>([^<]*)<\/span>/g), (match) => match[1])
}

function buttonTag(html: string, label: string): string {
  const match = html.match(new RegExp(`<button[^>]*aria-label="${label}"[^>]*>`))
  return match ? match[0] : ''
}

describe('the library title row', () => {
  it('标题栏一行含选择器·设置·刷新·搜索，树内不再有搜索行', () => {
    const html = markup({ nodes: [node('a', '甲', 0)] })
    const spaceSpan = elementSpan(html, 'class="nz-space"')
    const drawerSpan = elementSpan(html, 'class="nz-search-drawer"')
    const treeSpan = elementSpan(html, 'class="nz-tree"')
    expect(spaceSpan.start).toBeGreaterThan(-1)
    expect(spaceSpan.end).toBeGreaterThan(spaceSpan.start)
    expect(drawerSpan.start).toBeGreaterThan(spaceSpan.end)
    expect(treeSpan.start).toBeGreaterThan(drawerSpan.end)

    const header = html.slice(spaceSpan.start, spaceSpan.end)
    const settings = header.indexOf('aria-label="空间设置"')
    const refresh = header.indexOf('aria-label="刷新目录"')
    const search = header.indexOf('aria-label="搜索"')
    expect(settings).toBeGreaterThan(-1)
    expect(refresh).toBeGreaterThan(settings)
    expect(search).toBeGreaterThan(refresh)
    expect(header.match(/aria-label="刷新目录"/g)?.length).toBe(1)
    expect(header.match(/aria-label="搜索"/g)?.length).toBe(1)
    for (const label of ['空间设置', '刷新目录', '搜索']) {
      expect(buttonTag(html, label)).toContain(`title="${label}"`)
    }
    expect(header).toContain('aria-label="刷新目录"')
    expect(header).toContain('aria-label="搜索"')
    const searchAt = header.lastIndexOf('aria-label="搜索"')
    const searchMarkup = header.slice(searchAt, header.indexOf('</button>', searchAt))
    expect(searchMarkup).toContain('<circle cx="11" cy="11" r="7"')
    expect(html).not.toContain('nz-tree-tools')
    expect(html.match(/aria-label="刷新目录"/g)?.length).toBe(1)
    expect(html.match(/aria-label="搜索"/g)?.length).toBe(1)
  })

  it('names the four controls in English when the locale is English', () => {
    const html = markup({ zh: false })
    const spaceSpan = elementSpan(html, 'class="nz-space"')
    const header = html.slice(spaceSpan.start, spaceSpan.end)
    expect(header).toContain('aria-label="Space settings"')
    expect(header).toContain('aria-label="Refresh tree"')
    expect(header).toContain('aria-label="Search"')
    expect(header.indexOf('aria-label="Space settings"')).toBeLessThan(header.indexOf('aria-label="Refresh tree"'))
    expect(header.indexOf('aria-label="Refresh tree"')).toBeLessThan(header.indexOf('aria-label="Search"'))
    for (const label of ['Space settings', 'Refresh tree', 'Search']) {
      expect(buttonTag(html, label)).toContain(`title="${label}"`)
    }
    expect(html).toContain('placeholder="Search titles…"')
  })

  it('.nz-space 与 .nz-tree 是 .nz-side 下的兄弟', () => {
    const html = markup()
    const spaceSpan = elementSpan(html, 'class="nz-space"')
    const drawerSpan = elementSpan(html, 'class="nz-search-drawer"')
    const treeSpan = elementSpan(html, 'class="nz-tree"')
    expect(spaceSpan.end).toBeLessThanOrEqual(drawerSpan.start)
    expect(drawerSpan.end).toBeLessThanOrEqual(treeSpan.start)
    expect(treeSpan.start).toBeGreaterThan(spaceSpan.end)
    expect(html.startsWith('<aside class="nz-side">')).toBe(true)
    expect(html.endsWith('</aside>')).toBe(true)
  })
})

describe('the search drawer', () => {
  it('放大镜按钮的 aria 与抽屉开关对应', () => {
    const closed = markup()
    const buttonClosed = buttonTag(closed, '搜索')
    expect(buttonClosed).toContain('aria-expanded="false"')
    expect(buttonClosed).toContain('aria-controls="nz-search-drawer"')
    expect(closed).toContain('id="nz-search-drawer"')
    expect(closed).toContain('data-open="false"')
    expect(closed).toMatch(/class="nz-search-drawer-inner"[^>]*\binert\b/)
    const closedDrawerSpan = elementSpan(closed, 'class="nz-search-drawer"')
    const closedDrawer = closed.slice(closedDrawerSpan.start, closedDrawerSpan.end)
    expect(closedDrawer).toMatch(/<input[^>]*class="nz-search"[^>]*tabindex="-1"/)
    expect(closedDrawer).toContain('placeholder="搜索标题…"')

    const open = markup({ searchOpen: true })
    const buttonOpen = buttonTag(open, '搜索')
    expect(buttonOpen).toContain('aria-expanded="true"')
    expect(buttonOpen).toContain('aria-controls="nz-search-drawer"')
    expect(open).toContain('id="nz-search-drawer"')
    expect(open).toContain('data-open="true"')
    expect(open).not.toMatch(/\binert\b/)
    const openDrawerSpan = elementSpan(open, 'class="nz-search-drawer"')
    const openDrawer = open.slice(openDrawerSpan.start, openDrawerSpan.end)
    const inputTag = openDrawer.match(/<input[^>]*>/)?.[0] ?? ''
    expect(inputTag).toContain('class="nz-search"')
    expect(inputTag).not.toContain('tabindex')
  })
})

describe('the search filter', () => {
  const nodes = [node('a', 'Nano甲', 0), node('b', 'nano乙', 1), node('c', '丙', 2)]

  it('输入关键词后只列出匹配节点，清空恢复完整树', () => {
    const filtered = markup({ nodes, filter: 'NANO' })
    expect(labels(filtered)).toEqual(['Nano甲', 'nano乙'])
    expect(labels(filtered)).not.toContain('丙')

    expect(labels(markup({ nodes, filter: '' }))).toEqual(['Nano甲', 'nano乙', '丙'])
    expect(labels(markup({ nodes, filter: '无此词' }))).toEqual(['Nano甲', 'nano乙', '丙'])
  })
})

describe('the page and the panel share the view', () => {
  it('面板与页面渲染的是同一个组件，不依赖 .nz 外层', () => {
    const html = markup()
    expect(html).toContain('class="nz-side"')
    expect(html).toContain('class="nz-search-drawer"')
    expect(html).not.toContain('class="nz"')
    expect(html).not.toContain('panel-view')
  })
})
