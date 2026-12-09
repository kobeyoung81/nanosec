// Where the composer's popovers live, checked at the source.
//
// jsdom does no layout, so this pins the wiring instead: both popovers render
// through ComposerPopover, and ComposerPopover renders into <body> with
// position: fixed. That is what keeps them out of the composer's scrolling
// <form>, whose overflow-y-auto clipped the CPU menu's top 56px (diagnosed on
// dev; see workspace/reports/composer-menu-diagnosis).
//
// The three-layer z contract below is kept as well: it is what made the toolbar
// clickable again after a previous attempt raised the field box above it.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const PAGE = fileURLToPath(new URL('./AgentPage.tsx', import.meta.url))
const POPOVER = fileURLToPath(new URL('../components/composer/ComposerPopover.tsx', import.meta.url))
// The geometry moved into one module when the channel and the chat started sharing
// it; the layer contract is asserted there, which is stronger than asserting it on
// one of the two callers.
const STYLES = fileURLToPath(new URL('../components/chat/composerStyles.ts', import.meta.url))
const FRAME = fileURLToPath(new URL('../components/chat/ComposerFrame.tsx', import.meta.url))

function read(path: string): string {
  return readFileSync(path, 'utf8')
}

describe('composer layers', () => {
  it('lifts the wrapper, not the field box', () => {
    const styles = read(STYLES)
    // The wrapper lives in the frame, and the page no longer draws one of its
    // own: one composer box, two callers.
    expect(read(FRAME)).toContain("'relative z-40 w-full'")
    expect(read(PAGE)).not.toContain('className="relative z-40 w-full"')
    expect(styles).toContain("'relative z-10 w-full rounded-md border border-input bg-transparent")
  })

  it('keeps the toolbar above the field box', () => {
    const styles = read(STYLES)
    // The toolbar is `absolute inset-x-px bottom-px z-20`: it must stay above
    // the z-10 box, so the box may never carry the wrapper's z-40.
    expect(styles).toContain("'absolute inset-x-px bottom-px z-20 flex h-11 items-center")
    expect(styles).not.toContain("'relative z-40 w-full rounded-md")
  })

  it('renders both composer popovers through ComposerPopover', () => {
    const text = read(PAGE)
    expect(text).toContain("import { ComposerPopover } from '../components/composer/ComposerPopover'")
    // CPU settings (right-aligned) and instructions (left-aligned).
    expect(text).toMatch(/<ComposerPopover[\s\S]*?align="right"/)
    expect(text).toMatch(/<ComposerPopover[\s\S]*?align="left"/)
    // No popover may go back to absolute positioning inside the form: that is
    // the shape that was clipped.
    expect(text).not.toContain('absolute bottom-full right-0 z-50')
    expect(text).not.toContain('absolute bottom-full left-0 z-50')
  })

  it('portals the panel to body as a fixed layer', () => {
    const text = read(POPOVER)
    expect(text).toContain('createPortal(')
    expect(text).toContain('document.body')
    expect(text).toContain("'fixed z-50 overflow-hidden rounded-lg border bg-card shadow-xl'")
    // The close rules are part of the contract: a fixed panel does not follow
    // its trigger, so stale positions must close instead of drifting.
    expect(text).toContain("addEventListener('scroll', onScroll, true)")
    expect(text).toContain("addEventListener('resize', onScroll)")
  })
})
