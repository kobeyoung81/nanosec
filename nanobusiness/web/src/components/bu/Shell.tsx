// One drawer shell for every definition form: title, scrolling body, and a
// footer with save / delete / cancel. The caller owns the draft state.
import type { ReactNode } from 'react'
import type { PanelContext } from '../../contract'

type Ui = Record<string, any>

export function FormDrawer({ ctx, open, title, description, kind, children, onClose, onSave, onDelete, saving, error }: {
  ctx: PanelContext
  kind: string
  open: boolean
  title: string
  description?: string
  children: ReactNode
  onClose: () => void
  onSave: () => void
  onDelete?: () => void
  saving?: boolean
  error?: string
}) {
  const { Drawer, DrawerContent, DrawerFooter, Button } = ctx.ui as Ui
  return (
    <Drawer open={open} onOpenChange={(next: boolean) => { if (!next) onClose() }}>
      <DrawerContent
        title={title}
        description={description}
        className="w-[min(560px,calc(100vw-1rem))]"
        data-bu-form-drawer=""
        data-bu-form={kind}
      >
        <div className="flex flex-col gap-3">
          {children}
          {error && <div className="text-xs text-danger" data-form-error="">{error}</div>}
        </div>
        <DrawerFooter>
          {onDelete && (
            <Button variant="ghost" size="sm" className="mr-auto text-danger" data-form-delete="" onClick={onDelete}>
              {ctx.t('bu.console.form.delete')}
            </Button>
          )}
          <Button variant="outline" size="sm" onClick={onClose}>{ctx.t('bu.console.cancel')}</Button>
          <Button size="sm" disabled={saving} data-form-save="" onClick={onSave}>
            {ctx.t('bu.console.form.apply')}
          </Button>
        </DrawerFooter>
      </DrawerContent>
    </Drawer>
  )
}
