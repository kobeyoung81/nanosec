import { describe, expect, it } from 'vitest'
import app from '../App.tsx?raw'

// The business console and the backlog are two pages of one plugin manifest.
// PluginPage chooses by matching the manifest's page path against the location,
// so the shell's route has to span more than one segment: a bare /business route
// sent /business/todos to the catch-all, which lands on /agent.
describe('the business plugin routes', () => {
  it('spans the plugin page paths, not only the console root', () => {
    expect(app).toContain('<Route path="/business/*" element={<PluginPage />} />')
    expect(app).not.toContain('<Route path="/business" element={<PluginPage />} />')
  })
})
