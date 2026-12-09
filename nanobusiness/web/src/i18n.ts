// The host's translator, for the pure helpers that cannot take a component's t.
//
// The page and every panel install the shell's `ctx.t` on mount. A missing
// translation stays a key, which is what the i18n contract test catches.

import type { Translator } from './lib/buReasons'

let translate: Translator = (key) => key

export function setTranslator(fn: Translator): void {
  translate = fn
}

const i18n = {
  t: (key: string, options?: Record<string, unknown>): string => translate(key, options),
}

export default i18n
