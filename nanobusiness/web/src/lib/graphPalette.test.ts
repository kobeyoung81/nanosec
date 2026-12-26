// The projection's palette: eight role accents per theme and the edge colour.
//
// The colours are declared in styles.css and follow the shell's `.dark` class,
// so a theme switch needs no JS. What has to hold is arithmetic: no two role
// accents look alike, the edges read against the canvas and the task name reads
// against the card. Comparing the numbers here is cheaper than judging a
// screenshot, and it fails when someone edits a hex value.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { roleClass } from './buGraphLayout'

const styles = readFileSync(fileURLToPath(new URL('../styles.css', import.meta.url)), 'utf8')
const palette = readFileSync(
  fileURLToPath(new URL('../../../../nanoportal/web/src/styles/tokens.palette.css', import.meta.url)),
  'utf8',
)

/** block returns the body of the first rule starting at `opening`. */
function block(css: string, opening: string): string {
  const start = css.indexOf(opening)
  if (start < 0) throw new Error(`no block: ${opening}`)
  const open = css.indexOf('{', start)
  const close = css.indexOf('\n}', open)
  return css.slice(open + 1, close)
}

function vars(body: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const match of body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) {
    out[match[1]] = match[2].trim()
  }
  return out
}

const lightRoot = vars(block(styles, '\n:root {'))
const darkRoot = vars(block(styles, '\n.dark {'))
const lightTokens = vars(block(palette, "\n:root,\n[data-palette='slate'][data-theme='light'] {"))
const darkTokens = vars(block(palette, "\n.dark,\n[data-palette='slate'][data-theme='dark'] {"))

function rgb(hex: string): [number, number, number] {
  const clean = hex.trim().replace('#', '')
  const full = clean.length === 3 ? clean.split('').map((c) => c + c).join('') : clean
  return [0, 2, 4].map((i) => Number.parseInt(full.slice(i, i + 2), 16) / 255) as [number, number, number]
}

function linear(channel: number): number {
  return channel <= 0.04045 ? channel / 12.92 : Math.pow((channel + 0.055) / 1.055, 2.4)
}

function lab(hex: string): [number, number, number] {
  const [r, g, b] = rgb(hex).map(linear)
  const x = (r * 0.4124564 + g * 0.3575761 + b * 0.1804375) / 0.95047
  const y = r * 0.2126729 + g * 0.7151522 + b * 0.072175
  const z = (r * 0.0193339 + g * 0.119192 + b * 0.9503041) / 1.08883
  const f = (t: number) => (t > 216 / 24389 ? Math.cbrt(t) : (841 / 108) * t + 4 / 29)
  const fx = f(x)
  const fy = f(y)
  const fz = f(z)
  return [116 * fy - 16, 500 * (fx - fy), 200 * (fy - fz)]
}

function deltaE(a: string, b: string): number {
  const [l1, a1, b1] = lab(a)
  const [l2, a2, b2] = lab(b)
  return Math.hypot(l1 - l2, a1 - a2, b1 - b2)
}

function luminance(hex: string): number {
  const [r, g, b] = rgb(hex).map(linear)
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string): number {
  const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (high + 0.05) / (low + 0.05)
}

const ROLES = [1, 2, 3, 4, 5, 6, 7, 8]

const themes = [
  { name: 'light', root: lightRoot, tokens: lightTokens },
  { name: 'dark', root: darkRoot, tokens: darkTokens },
] as const

describe('role accents are pairwise distinct in both themes', () => {
  for (const theme of themes) {
    it(`keeps every pair of role colours at ΔE*ab 12 or more (${theme.name})`, () => {
      const colours = ROLES.map((n) => theme.root[`--bu-role-${n}`])
      for (const colour of colours) expect(colour, `--bu-role-* (${theme.name})`).toMatch(/^#[0-9a-f]{6}$/i)
      let min = Infinity
      for (let i = 0; i < colours.length; i++) {
        for (let j = i + 1; j < colours.length; j++) {
          min = Math.min(min, deltaE(colours[i], colours[j]))
        }
      }
      expect(min).toBeGreaterThanOrEqual(12)
    })
  }
})

describe('edge and label contrast meet thresholds', () => {
  for (const theme of themes) {
    it(`keeps the edges 3:1 against the canvas and the name 4.5:1 against the card (${theme.name})`, () => {
      expect(theme.root['--bu-edge']).toMatch(/^#[0-9a-f]{6}$/i)
      expect(contrast(theme.root['--bu-edge'], theme.tokens['--background'])).toBeGreaterThanOrEqual(3)
      expect(contrast(theme.tokens['--foreground'], theme.tokens['--card'])).toBeGreaterThanOrEqual(4.5)
    })
  }

  it('binds the node text and fills to the shell palette, not to literal colours', () => {
    expect(styles).toContain('.bu-node { fill: var(--card); stroke: currentColor; stroke-width: 1; }')
    expect(styles).toContain('.bu-node-picked { fill: var(--primary-weak); stroke-width: 2; }')
    expect(styles).toContain('.bu-node-name { fill: var(--foreground); font-size: 11px; font-weight: 600; }')
    expect(styles).toContain('.bu-node-key { fill: var(--muted-foreground); font-size: 9px; }')
    expect(styles).toContain('.bu-edge { fill: none; stroke: var(--bu-edge); stroke-width: 1.5; }')
    expect(styles).toContain('.bu-arrow-tip { fill: var(--bu-edge); }')
    expect(styles).toContain('.bu-role-label { font-size: 11px; font-weight: 600; fill: currentColor; }')
    for (const n of ROLES) {
      expect(styles).toContain(`.bu-role-${n} { color: var(--bu-role-${n}); }`)
    }
  })

  it('wraps the role classes at eight in column order', () => {
    expect(roleClass(0)).toBe('bu-role-1')
    expect(roleClass(7)).toBe('bu-role-8')
    expect(roleClass(8)).toBe('bu-role-1')
    expect(roleClass(9)).toBe('bu-role-2')
  })
})

describe('node label sizes are 11px / 9px', () => {
  it('keeps the name larger than the key by at least one pixel', () => {
    const name = /\.bu-node-name\s*\{[^}]*font-size:\s*(\d+(?:\.\d+)?)px/.exec(styles)
    const key = /\.bu-node-key\s*\{[^}]*font-size:\s*(\d+(?:\.\d+)?)px/.exec(styles)
    expect(name?.[1]).toBe('11')
    expect(key?.[1]).toBe('9')
    expect(Number(name?.[1]) - Number(key?.[1])).toBeGreaterThanOrEqual(1)
  })
})
