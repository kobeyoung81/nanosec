import { useCallback, useEffect, useState } from 'react'
import { Files, GitBranch } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '../../lib/utils'
import { readUserPath, writeUserPath } from '../../lib/browsingPath'
import { currentUser } from '../../lib/clientState'
import { browseResolutionKind, resolveUserBrowsePath } from '../../lib/userFilePath'
import { resolveGitSelection } from '../../lib/gitSelection'
import { getHost } from '../../host'
import { fetchAgentHome, listGitDir } from '../../lib/gitApi'
import { Spinner } from '../../ui/spinner'
import { GitFilesTab } from './GitFilesTab'
import { GitTab } from './GitTab'
import { setGitBrowserTab, useGitBrowserTab } from '../../lib/gitBrowserState'

export type GitBrowserPanelProps = {
  /**
   * The selected agent, passed by the workbench. Undefined means the portal
   * mount, which reads the host's focused agent instead.
   */
  selectedAgent?: string | null
  /** The pinned container access id, passed by the workbench. */
  containerAgentId?: string
  /** The selection gate result, passed by the workbench. */
  selectionReady?: boolean
}

export function GitBrowserPanel({ selectedAgent, containerAgentId, selectionReady }: GitBrowserPanelProps = {}) {
  // The workbench hands the selection state in as props (not through the host
  // singleton): another panel re-installing a host snapshot on its render must
  // not move the git browser back to the previous agent. The portal mount keeps
  // reading the host, where the shell writes the focused agent.
  const host = getHost()
  const {
    selected,
    access,
    ready,
  } = resolveGitSelection({
    propSelectedAgent: selectedAgent,
    propContainerAgentId: containerAgentId,
    propSelectionReady: selectionReady,
    hostAgentId: host.agentId,
    hostContainerAgentId: host.containerAgentId,
    hostSelectionReady: host.selectionReady,
  })
  const tab = useGitBrowserTab()
  const [path, setPath] = useState<string | null>(null)
  const [lastAgent, setLastAgent] = useState<string | null>(null)
  const [refreshKey, setRefreshKey] = useState(0)
  // The account whose state this is can become known after the panel mounts (a
  // hard refresh resolves the session while the workbench is already up) and the
  // remembered paths live in that account's namespace, so resolving before it is
  // known would read no memory at all.
  const account = currentUser()

  // Resolve the directory once the selection is settled: the user's remembered
  // directory on first load, the newly selected agent's home on a switch. The
  // path is not pinned to the previous selection (a remembered directory may
  // belong to another agent), only to the user.
  useEffect(() => {
    if (!access || !ready) {
      return
    }
    let cancelled = false
    void (async () => {
      const kind = browseResolutionKind(path !== null, lastAgent, selected)
      if (kind === 'none') {
        if (selected === null) {
          setLastAgent(null)
        }
        return
      }
      const readable = (candidate: string) => listGitDir(access, candidate).then(() => true, () => false)
      if (kind === 'initial') {
        const home = selected ? await fetchAgentHome(selected) : null
        if (cancelled) {
          return
        }
        const next = await resolveUserBrowsePath({
          kind: 'initial',
          remembered: readUserPath('gitBrowser'),
          defaultPath: home,
          readable,
        })
        if (cancelled) {
          return
        }
        setPath(next ?? '')
        if (next !== null) {
          writeUserPath('gitBrowser', next)
        }
        setLastAgent(selected)
        return
      }
      const home = await fetchAgentHome(selected as string)
      if (cancelled) {
        return
      }
      const next = await resolveUserBrowsePath({ kind: 'switch', defaultPath: home, readable })
      if (cancelled) {
        return
      }
      if (next !== null) {
        setPath(next)
        writeUserPath('gitBrowser', next)
      }
      setLastAgent(selected)
    })()
    return () => {
      cancelled = true
    }
  }, [access, selected, account, ready, path, lastAgent])

  const onPathChange = useCallback((next: string) => {
    setPath(next)
    writeUserPath('gitBrowser', next)
  }, [])

  const onMutated = () => setRefreshKey((k) => k + 1)

  const resolving = !ready || !access || path === null || (selected !== null && lastAgent !== selected)

  return (
    <div className="flex h-full min-h-0 flex-col bg-card">
      <div className="min-h-0 flex-1">
        {resolving ? (
          <div className="flex h-full items-center justify-center">
            <Spinner />
          </div>
        ) : tab === 'files' ? (
          <GitFilesTab
            agentId={access}
            targetAgentId={selected ?? access}
            path={path ?? ''}
            onPathChange={onPathChange}
            refreshKey={refreshKey}
          />
        ) : (
          <GitTab agentId={access} path={path ?? ''} onPathChange={onPathChange} onMutated={onMutated} />
        )}
      </div>
      <GitTabBar />
    </div>
  )
}

// GitTabBar is the Files/Git switcher, pinned to the bottom of the control.
function GitTabBar() {
  const { t } = useTranslation()
  const tab = useGitBrowserTab()
  const items = [
    { id: 'files' as const, icon: Files, label: t('gitBrowser.tabs.files') },
    { id: 'git' as const, icon: GitBranch, label: t('gitBrowser.tabs.git') },
  ]
  return (
    <div className="flex h-9 shrink-0 items-center gap-0.5 border-t px-1.5">
      {items.map((item) => (
        <button
          key={item.id}
          type="button"
          onClick={() => setGitBrowserTab(item.id)}
          className={cn(
            'flex h-7 flex-1 items-center justify-center gap-1 rounded px-2 text-xs font-medium transition-colors',
            tab === item.id ? 'bg-primary/10 text-primary' : 'text-muted-foreground hover:bg-accent hover:text-foreground',
          )}
        >
          <item.icon className="h-3.5 w-3.5" />
          {item.label}
        </button>
      ))}
    </div>
  )
}
