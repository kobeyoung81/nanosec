// The composer's frame: one bordered box, a field that grows, and a toolbar band
// that overlays the box's bottom edge.
//
// Both surfaces use it — a single-agent chat and a channel — because the design
// says the channel reuses the chat's regions and only swaps the *controls* in the
// composer (界面 §5). Before this, the channel drew its own `textarea` beside a
// button, so the two pages had different field heights, different focus rings and
// different toolbar layers: the same conversation looked like two products.
//
// The field's own bottom margin reserves the band the toolbar covers; the
// toolbar's opaque background hides anything scrolled behind it. That pairing is
// the part that must not drift, which is why it lives here rather than in either
// caller.
import type { ReactNode, RefObject } from 'react'

import { Textarea } from '../ui/textarea'
import { cn } from '../../lib/utils'
import { COMPOSER_BOX_CLASS, COMPOSER_FIELD_CLASS, COMPOSER_TOOLBAR_CLASS } from './composerStyles'

export type ComposerFrameProps = {
  value: string
  onChange: (value: string, caret: number) => void
  onKeyDown?: (event: React.KeyboardEvent<HTMLTextAreaElement>) => void
  onPaste?: (event: React.ClipboardEvent<HTMLTextAreaElement>) => void
  placeholder?: string
  disabled?: boolean
  /** Replaces the field itself (the dictation preview does this). */
  field?: ReactNode
  /** Chips and hints that sit above the box. */
  above?: ReactNode
  /** The controls drawn in the bottom band. */
  toolbar: ReactNode
  toolbarRef?: RefObject<HTMLDivElement | null>
  /** Width tier the toolbar adapts to (chat only; omitted leaves no data-fit). */
  toolbarFit?: string | number
  toolbarClass?: string
  inputRef?: RefObject<HTMLTextAreaElement | null>
  /** Extra classes on the bordered box (a goal being described tints it). */
  boxClass?: string
  className?: string
}

export function ComposerFrame({
  value,
  onChange,
  onKeyDown,
  onPaste,
  placeholder,
  disabled,
  field,
  above,
  toolbar,
  toolbarRef,
  toolbarFit,
  toolbarClass,
  inputRef,
  boxClass,
  className,
}: ComposerFrameProps) {
  return (
    <div className={cn('relative z-40 w-full', className)}>
      <div
        className="pointer-events-none absolute -inset-px z-0 rounded-lg shadow-[0_0_14px_-6px] shadow-primary/20"
        aria-hidden
      />
      {above}
      {/* The field and its toolbar are one bordered box. The field is what grows
          and scrolls; the toolbar overlays the band its `mb-12` reserves. */}
      <div className={cn(COMPOSER_BOX_CLASS, boxClass)}>
        {field ?? (
          <Textarea
            ref={inputRef}
            rows={3}
            value={value}
            onChange={(event) => onChange(event.target.value, event.target.selectionStart ?? event.target.value.length)}
            onKeyDown={onKeyDown}
            onPaste={onPaste}
            placeholder={placeholder}
            data-composer-input=""
            disabled={disabled}
            className={COMPOSER_FIELD_CLASS}
          />
        )}
      </div>
      <div
        ref={toolbarRef}
        data-composer-toolbar=""
        data-fit={toolbarFit}
        className={cn(COMPOSER_TOOLBAR_CLASS, toolbarClass)}
      >
        {toolbar}
      </div>
    </div>
  )
}
