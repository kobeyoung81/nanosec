import { describe, expect, it } from 'vitest'

import { toContent, type ApiSpec } from './buData'

const spec: ApiSpec = {
  business_unit: {
    id: 'software-team',
    parameters: [
      { id: 'client', type: 'string', required: true },
      { id: 'sla_hours', type: 'number', default: 48 },
    ],
    roles: [
      { id: 'product_owner', name: '产品负责人', kind: 'human' },
      { id: 'product_agent', name: '产品智能体', kind: 'agent' },
      { id: 'reviewer', name: '评审' },
    ],
    assets: [{ id: 'policy.md', name: '规范' }],
    workflows: [
      {
        id: 'prd_delivery',
        name: 'PRD 交付',
        parameters: [{ id: 'coverage', type: 'number', default: 80 }],
        assets: [
          { id: 'brief.md', name: '简报', scope: 'workflow' },
          { id: 'policy.md', name: '规范' },
        ],
        tasks: [
          { id: 'R1', grant: 'role:product_owner' },
          { id: 'R2', grant: 'role:reviewer' },
        ],
        transitions: [{ activate: 'R2' }],
      },
      {
        id: 'release',
        name: '发布',
        tasks: [{ id: 'RP1', grant: 'role:product_owner' }],
        transitions: [],
      },
    ],
  },
}

describe('toContent', () => {
  it('lists unit and workflow parameters with their scope', () => {
    const content = toContent(spec)
    expect(content.parameters.map((p) => `${p.id}:${p.scope}`)).toEqual([
      'client:unit',
      'sla_hours:unit',
      'coverage:PRD 交付',
    ])
    expect(content.parameters[0].required).toBe(true)
    expect(content.parameters[1].default).toBe(48)
  })

  it('dedupes assets and keeps the first declaration', () => {
    const content = toContent(spec)
    expect(content.assets.map((a) => a.id)).toEqual(['policy.md', 'brief.md'])
    expect(content.assets[0].scope).toBe('unit')
    expect(content.assets[0].name).toBe('规范')
    expect(content.assets[1].id).toBe('brief.md')
    expect(content.assets[1].name).toBe('简报')
  })

  it('marks roles referenced by a grant and keeps their kind', () => {
    const content = toContent(spec)
    const byId = Object.fromEntries(content.roles.map((r) => [r.id, r]))
    expect(byId.product_owner.referenced).toBe(true)
    expect(byId.reviewer.referenced).toBe(true)
    expect(byId.product_agent.referenced).toBe(false)
    expect(byId.product_agent.kind).toBe('agent')
    expect(byId.reviewer.kind).toBe('human')
  })

  it('counts each workflow independently', () => {
    const content = toContent(spec)
    expect(content.workflows).toEqual([
      { id: 'prd_delivery', name: 'PRD 交付', tasks: 2, transitions: 1, assets: 2 },
      { id: 'release', name: '发布', tasks: 1, transitions: 0, assets: 0 },
    ])
  })

  it('is empty, not broken, for a definition without a spec', () => {
    expect(toContent(undefined)).toEqual({ parameters: [], assets: [], workflows: [], roles: [] })
  })
})
