// The row's "⋯" menu is revealed by `.nz-node:hover`, which a phone never fires:
// on touch the menu stayed at opacity 0 on every row but the active one, so
// renaming, moving, sharing or deleting any other document was unreachable. These
// checks pin the way out — and the fact that the desktop behaviour did not change.

import { describe, expect, it } from 'vitest'
import styles from './styles.css?raw'

describe('row menu on a pointer without hover', () => {
  it('stands the menu up when there is no hover', () => {
    const at = styles.indexOf('@media (hover: none)')
    expect(at).toBeGreaterThan(-1)
    // Read the block that follows rather than matching braces: the rule is one
    // declaration and the assertion should not depend on its formatting.
    const block = styles.slice(at, at + 200)
    expect(block).toContain('.nz-rowmenu')
    expect(block).toContain('opacity: 1')
  })

  it('keeps the desktop reveal-on-hover behaviour', () => {
    expect(styles).toContain('.nz-node:hover .nz-rowmenu')
    expect(styles).toContain('.nz-node.active .nz-rowmenu')
    expect(styles).toMatch(/\.nz-rowmenu \{[^}]*opacity: 0/)
  })

  it('shows the menu when it has keyboard focus', () => {
    expect(styles).toMatch(/\.nz-rowmenu:focus-visible \{[^}]*opacity: 1/)
  })

  it('leaves the reserved gutter for the menu in place', () => {
    // The menu is absolutely positioned in this padding; without it an always
    // visible "⋯" would sit on top of the label.
    expect(styles).toMatch(/\.nz-node \{[^}]*padding: 4px 26px 4px 6px/)
  })
})

function ruleBody(css: string, selector: string): string {
  const at = css.indexOf(`${selector} {`)
  if (at < 0) return ''
  const open = css.indexOf('{', at)
  const close = css.indexOf('}', open)
  return open < 0 || close < 0 ? '' : css.slice(open + 1, close)
}

describe('search and refresh live in the title row', () => {
  it('标题栏在滚动容器之外', () => {
    const tree = ruleBody(styles, '.nz-tree')
    expect(tree).toContain('overflow: auto')
    expect(styles).not.toContain('.nz-tree-tools')
    expect(styles).not.toMatch(/\.nz-tree[^{}]*\.nz-space[^{}]*\{/)
    expect(styles).not.toMatch(/\.nz-tree[^{}]*\.nz-search-drawer[^{}]*\{/)
    expect(ruleBody(styles, '.nz-space')).toContain('gap: 6px')
  })

  it('抽屉不在滚动容器内', () => {
    expect(styles).toContain('.nz-search-drawer {')
    expect(styles).not.toMatch(/\.nz-tree[^{}]*\.nz-search-drawer[^{}]*\{/)
  })

  it('收起态抽屉不渲染且不可见', () => {
    const closed = ruleBody(styles, '.nz-search-drawer')
    expect(closed).toContain('display: none')
    expect(closed).toContain('visibility: hidden')
    expect(closed).toContain('height: 48px')
    expect(closed).toContain('overflow: hidden')
    expect(closed).toContain('flex: none')
  })

  it('搜索抽屉有 Chrome 103 可插值、且带动输入框自身高度的下滑过渡', () => {
    const open = ruleBody(styles, '.nz-search-drawer[data-open="true"]')
    expect(open).toContain('display: block')
    expect(open).toContain('visibility: visible')
    expect(open).toContain('animation: nz-search-drawer-open 180ms ease-out')
    expect(styles).toMatch(
      /@keyframes\s+nz-search-drawer-open\s*\{[\s\S]*?from\s*\{[^}]*height:\s*0\s*;[\s\S]*?to\s*\{[^}]*height:\s*48px\s*;/,
    )
    const inner = ruleBody(styles, '.nz-search-drawer-inner')
    expect(inner).toContain('height: 100%')
    expect(inner).toContain('display: flex')
    expect(inner).toContain('align-items: stretch')
    expect(inner).toContain('padding: 6px 12px')
    const input = ruleBody(styles, '.nz-search-drawer-inner .nz-search')
    expect(input).toContain('width: 100%')
    expect(input).toContain('height: 100%')
    expect(input).toContain('margin: 0')
    // grid-template-rows interpolation only lands in Chrome 107; this repo's
    // floor is chrome103.
    expect(styles).not.toContain('grid-template-rows')
  })

  it('keeps the drawer rule free of the .nz page frame', () => {
    expect(styles).not.toMatch(/\.nz\s*>\s*\.nz-search-drawer/)
    expect(styles).not.toMatch(/\.nz\s+\.nz-search-drawer/)
  })
})
