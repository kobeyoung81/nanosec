// The token every business request carries.
//
// The page and the panels are hosted by the portal, so they never own a session;
// each entry installs the token it received in its context. Keeping it here (and
// not in buApi's call sites) means the data client stays a plain module.

let token = ''

export function setBuToken(next: string): void {
  token = next
}

export async function authorizedFetch(input: string, init?: RequestInit): Promise<Response> {
  const headers = new Headers(init?.headers)
  if (token) {
    headers.set('Authorization', `Bearer ${token}`)
  }
  return fetch(input, { ...init, headers })
}
