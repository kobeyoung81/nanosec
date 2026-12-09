/** What a task asset body says, or an empty string when it has no inline text.
 *  A url, a repository, an artifact or a revision 0 has nothing to show, and
 *  saying so plainly beats rendering the address as if it were the document. */
export function bodyText(access: unknown): string {
  if (!access || typeof access !== 'object' || Array.isArray(access)) return ''
  const { kind, text } = access as { kind?: unknown; text?: unknown }
  if (kind !== 'text' || typeof text !== 'string') return ''
  return text
}

/** A revise must say why. An approval may be silent. */
export function reviewNeedsComment(outcome: string, comment: string): boolean {
  return outcome === 'revise' && comment.trim() === ''
}
