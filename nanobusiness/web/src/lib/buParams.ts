// Parameter values for the start dialog.
//
// The dialog never invents a value: an empty field is "not supplied", which the
// server turns into a default or a 400. Keeping the rule here as a pure function
// is what lets the same checks be asserted without a browser.

export type ParamDecl = {
  id: string
  type: string
  required: boolean
  default?: unknown
  description?: string
  enum?: unknown[]
}

export type ParamInput = string | boolean

export type BuildResult = {
  params: Record<string, unknown>
  errors: string[]
}

function isEmpty(v: ParamInput | undefined): boolean {
  return v === undefined || v === '' || v === null
}

/** coerce turns one form value into the JSON shape the definition asks for. */
function coerce(decl: ParamDecl, raw: ParamInput): { value?: unknown; error?: string } {
  switch (decl.type) {
    case 'number': {
      const n = Number(raw)
      if (Number.isNaN(n)) return { error: `${decl.id} 需要数字` }
      return { value: n }
    }
    case 'boolean':
      return { value: raw === true || raw === 'true' }
    case 'object':
    case 'array': {
      try {
        return { value: JSON.parse(String(raw)) }
      } catch {
        return { error: `${decl.id} 不是合法 JSON` }
      }
    }
    default:
      return { value: String(raw) }
  }
}

/**
 * buildParams checks the form against the declarations and returns exactly what
 * `POST /workflows` receives. An enum value is compared as text so "true" and
 * true match the same candidate.
 */
export function buildParams(decls: ParamDecl[], values: Record<string, ParamInput>): BuildResult {
  const params: Record<string, unknown> = {}
  const errors: string[] = []
  for (const decl of decls) {
    const raw = values[decl.id]
    if (isEmpty(raw)) {
      if (decl.default !== undefined && decl.default !== null) {
        params[decl.id] = decl.default
        continue
      }
      if (decl.required) errors.push(`${decl.id} 是必填项`)
      continue
    }
    const got = coerce(decl, raw as ParamInput)
    if (got.error) {
      errors.push(got.error)
      continue
    }
    if (decl.enum && decl.enum.length > 0) {
      const hit = decl.enum.some((c) => String(c) === String(got.value))
      if (!hit) {
        errors.push(`${decl.id} 只能是 ${decl.enum.map((c) => String(c)).join(' / ')}`)
        continue
      }
    }
    params[decl.id] = got.value
  }
  return { params, errors }
}

/** initialValues pre-fills defaults so the common case is one click. */
export function initialValues(decls: ParamDecl[]): Record<string, ParamInput> {
  const out: Record<string, ParamInput> = {}
  for (const d of decls) {
    if (d.default === undefined || d.default === null) continue
    out[d.id] = typeof d.default === 'boolean' ? d.default : String(d.default)
  }
  return out
}
