// What a task actually submits.
//
// The review form's select starts from 'done' (the execute default), but a
// review task only accepts approved / revise / rejected. The browser rendered
// the first option — "approved" — while the state still said 'done', so every
// review submit failed with "outcome not allowed for this task: done".
//
// Keeping the mapping in one pure function means the select and the request
// cannot disagree again, and the case is testable without a DOM.
export function submitOutcome(isReview: boolean, outcome: string): string {
  if (!isReview) return 'done'
  return outcome === 'done' ? 'approved' : outcome
}
