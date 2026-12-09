import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

// The page's warning notes are the reason this file exists: `bg-warning/5`
// compiles to an unconditional `var(--warning)` fallback and a color-mix form.
// An engine without color-mix kept the first, which painted the note in the full
// palette colour and swallowed its own text (also --warning). These assertions
// pin the rgb() fallbacks so a future Tailwind upgrade cannot remove them
// silently.
const here = dirname(fileURLToPath(import.meta.url))
const css = readFileSync(resolve(here, 'styles.css'), 'utf8')

const marker = '@supports not (background-color: color-mix'
const start = css.indexOf(marker)
const block = start >= 0 ? css.slice(start) : ''

const FALLBACKS = [
  ['bg-warning\\/5', 'background-color', '180 83 9 / 0.05'],
  ['border-warning\\/40', 'border-color', '180 83 9 / 0.4'],
  ['bg-danger\\/5', 'background-color', '217 45 32 / 0.05'],
  ['border-danger\\/40', 'border-color', '217 45 32 / 0.4'],
  ['bg-success\\/5', 'background-color', '14 138 95 / 0.05'],
  ['border-success\\/40', 'border-color', '14 138 95 / 0.4'],
  ['bg-accent\\/40', 'background-color', '231 237 246 / 0.4'],
  ['bg-muted-foreground\\/50', 'background-color', '76 92 114 / 0.5'],
] as const

const DARK = [
  ['bg-warning\\/5', 'background-color', '245 181 68 / 0.05'],
  ['border-warning\\/40', 'border-color', '245 181 68 / 0.4'],
  ['bg-danger\\/5', 'background-color', '255 107 107 / 0.05'],
  ['border-danger\\/40', 'border-color', '255 107 107 / 0.4'],
  ['bg-success\\/5', 'background-color', '61 214 140 / 0.05'],
  ['border-success\\/40', 'border-color', '61 214 140 / 0.4'],
  ['bg-accent\\/40', 'background-color', '29 42 59 / 0.4'],
  ['bg-muted-foreground\\/50', 'background-color', '169 183 200 / 0.5'],
] as const

describe('styles.css opacity fallbacks', () => {
  it('guards the rgb fallbacks behind a color-mix feature query', () => {
    expect(start).toBeGreaterThan(-1)
    expect(block.trimEnd().endsWith('}')).toBe(true)
  })

  for (const [cls, prop, value] of FALLBACKS) {
    it(`declares a light-mode fallback for .${cls}`, () => {
      expect(block).toContain(`.${cls} { ${prop}: rgb(${value}); }`)
    })
  }

  for (const [cls, prop, value] of DARK) {
    it(`declares a dark-mode fallback for .${cls}`, () => {
      expect(block).toContain(`.dark .${cls} { ${prop}: rgb(${value}); }`)
    })
  }
})
