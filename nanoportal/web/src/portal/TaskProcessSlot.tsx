// The read-only process transcript a panel embeds.
//
// The component is the workspace module's (it owns the chat's MessageGroup,
// history mapping and WebSocket runtime), and the manifest says where to find
// it. The shell borrows it and hands over the page's context, exactly as it does
// for the file browser: one implementation of the transcript, shared between the
// chat page and a task's 「过程」 drawer.

import { createElement, useEffect, useState, type ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import type { PageContext } from './contract'
import { loadExportedComponent } from './loader'
import { getPageHost } from './pageHost'
import { useRemoteManifests } from './registry'
import { Spinner } from '../components/ui/spinner'

type TaskProcessProps = { ctx: PageContext; sessionId: string; agentId?: string }

function useProvidedTaskProcess(): { Provided: ComponentType<TaskProcessProps> | null; loading: boolean } {
  const { entries, loading: manifestsLoading } = useRemoteManifests()
  const spec = entries.find((entry) => entry.manifest.provides?.taskProcess)?.manifest
  const module = spec?.provides?.taskProcess.module ?? ''
  const exported = spec?.provides?.taskProcess.export ?? ''
  const entry = spec?.entry ?? ''
  const [component, setComponent] = useState<ComponentType<TaskProcessProps> | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!entry || !module || !exported) {
      return
    }
    let alive = true
    loadExportedComponent<TaskProcessProps>({ entry, module, export: exported })
      .then((loaded) => {
        if (alive) {
          setComponent(() => loaded)
        }
      })
      .catch((error: unknown) => {
        console.warn('[portal] the provided task process did not load:', error)
        if (alive) {
          setFailed(true)
        }
      })
    return () => {
      alive = false
    }
  }, [entry, module, exported])

  const expected = Boolean(entry && module && exported)
  const loading = manifestsLoading || (expected && !component && !failed)
  return { Provided: component, loading }
}

export function TaskProcessSlot({ sessionId, agentId }: { sessionId: string; agentId?: string }) {
  const { t } = useTranslation()
  const { Provided, loading } = useProvidedTaskProcess()
  const host = getPageHost()
  if (loading) {
    return (
      <div className="flex h-full min-h-[8rem] items-center justify-center p-4">
        <Spinner />
      </div>
    )
  }
  if (!Provided || !host) {
    return (
      <div
        data-task-process-unavailable="1"
        className="flex h-full min-h-[8rem] items-center justify-center p-4 text-center text-sm text-muted-foreground"
      >
        {t('pluginUnavailable.taskProcess')}
      </div>
    )
  }
  // createElement rather than JSX: the component type arrives from a hook, which
  // the compiler's static-components rule cannot prove is a component.
  return createElement(Provided, { ctx: host, sessionId, agentId })
}
