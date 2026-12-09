// The shell's page and panel contract, structurally.
//
// The portal's contract module is the source of truth; this copy exists because
// the two builds are separate applications. A field a page needs must be added
// there before it may be used here.

export type Toast = {
  success: (message: string) => void
  info: (message: string) => void
  warning: (message: string) => void
  error: (message: string) => void
}

export type PortalApi = {
  get: <T>(path: string, base?: string) => Promise<T>
  post: <T>(path: string, body: unknown, base?: string) => Promise<T>
  put: <T>(path: string, body: unknown, base?: string) => Promise<T>
  patch: <T>(path: string, body: unknown, base?: string) => Promise<T>
  del: <T>(path: string, base?: string) => Promise<T>
  bases: { portalConsole: string; admin: string; user: string; workspace: string; auth: string; business?: string }
}

export type PanelContext = {
  token: string
  userId: string
  locale: string
  theme: 'light' | 'dark'
  navigate: (path: string) => void
  agentId?: string
  t: (key: string, options?: Record<string, unknown>) => string
  // The design-system components the shell injects; typed loosely on purpose,
  // the contract module owns the real prop types.
  ui: Record<string, any>
  api: PortalApi
  toast: Toast
  openPanel?: (panelId: string) => void
}

export type PageContext = PanelContext & {
  query: Record<string, string>
  params: Record<string, string>
  setCrumb: (label: string | null, title?: string) => void
}
