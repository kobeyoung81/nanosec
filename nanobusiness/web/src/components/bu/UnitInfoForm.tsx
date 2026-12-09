// The unit's own identity: name, version and description. The id is the path
// key and cannot change, so it is shown but not editable.
import { useState } from 'react'
import type { PanelContext } from '../../contract'
import { TextArea, TextInput } from './fields'

type Ui = Record<string, any>

export function UnitInfoForm({ ctx, open, value, onClose, onSave }: {
  ctx: PanelContext
  open: boolean
  value: { id: string; name: string; version: string; description: string }
  onClose: () => void
  onSave: (patch: { name: string; version: string; description: string }) => void
}) {
  const { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter, Button } = ctx.ui as Ui
  const [name, setName] = useState(value.name)
  const [version, setVersion] = useState(value.version)
  const [description, setDescription] = useState(value.description)
  const [error, setError] = useState('')

  const save = () => {
    if (name.trim() === '') { setError(ctx.t('bu.console.form.needName')); return }
    onSave({ name, version, description })
  }

  return (
    <Dialog open={open} onOpenChange={(next: boolean) => { if (!next) onClose() }}>
      <DialogContent data-bu-unit-form="" className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{ctx.t('bu.console.unitInfo')}</DialogTitle>
          <DialogDescription>{value.id}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <TextInput ctx={ctx} label={ctx.t('bu.console.form.name')} value={name} onChange={setName} />
          <div className="text-xs text-muted-foreground" data-definition-name-hint="">{ctx.t('bu.unit.nameHint')}</div>
          <TextInput ctx={ctx} label={ctx.t('bu.console.form.version')} value={version} onChange={setVersion} mono />
          <TextArea ctx={ctx} label={ctx.t('bu.console.form.description')} value={description} onChange={setDescription} rows={3} />
          {error && <div className="text-xs text-danger">{error}</div>}
        </div>
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>{ctx.t('bu.console.cancel')}</Button>
          <Button size="sm" data-unit-save="" onClick={save}>{ctx.t('bu.console.form.apply')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
