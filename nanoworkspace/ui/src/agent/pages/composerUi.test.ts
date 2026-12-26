// Source contracts for the composer's three changes: two trailing controls and
// the compact mode toggle, attachment thumbnails/videos, and message media.
//
// nanoworkspace/ui has no DOM in its test runner (vitest, node environment), so
// these pin the wiring at the source while the pure decisions live in their own
// unit tests (composerButtons.test.ts, attachments.test.ts,
// historyMessages.test.ts).

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')

function between(text: string, start: string, end: string): string {
  const from = text.indexOf(start)
  if (from < 0) {
    throw new Error(`missing start: ${start}`)
  }
  const to = text.indexOf(end, from + start.length)
  if (to < 0) {
    throw new Error(`missing end after ${start}: ${end}`)
  }
  return text.slice(from, to)
}

const page = read('./AgentPage.tsx')
const messageList = read('../components/chat/MessageList.tsx')
const messageMedia = read('../components/chat/MessageMedia.tsx')
const mediaUrl = read('../lib/mediaUrl.ts')
const useAgent = read('../hooks/useAgent.ts')
const composerFit = read('../hooks/composerFit.ts')
const zh = JSON.parse(read('../../../../../nanoportal/web/src/i18n/locales/zh-CN.json')) as {
  composer: Record<string, string>
}
const en = JSON.parse(read('../../../../../nanoportal/web/src/i18n/locales/en.json')) as {
  composer: Record<string, string>
}

describe('composer trailing controls', () => {
  it('两个按钮各自渲染：MicButton 与 SendButton 同时在尾部，不再有 trailing 单选', () => {
    expect(page).toContain('<MicButton')
    expect(page).toContain('<SendButton')
    expect(page).toContain('<StopButton')
    expect(page).not.toContain('trailingAction')
    expect(page).not.toContain("trailing === 'mic'")
    expect(page).not.toContain("trailing === 'stop-turn'")
    expect(page).not.toContain("trailing === 'spinner'")
    expect(page).toContain('data-composer-mic=""')
    expect(page).toContain('disabled={!micEnabled}')
    expect(page).toContain("t('composer.voice.tapToTalk')")
    expect(page).toContain("t('composer.voice.tapToTalkWithKey'")
    expect(page).toContain("t('composer.voice.tapToStop')")
    expect(page).toContain("t('common.send')")
    expect(page).toContain("t('common.stop')")
    const trailing = page.slice(page.indexOf('TOOLBAR_TRAILING_TIER_CLASS[tier]'))
    expect(trailing).toContain("<MicButton")
    const micAt = trailing.indexOf('<MicButton')
    expect(trailing.indexOf('<SendButton')).toBeGreaterThan(micAt)
    expect(trailing.indexOf('<StopButton')).toBeGreaterThan(micAt)
  })

  it('紧凑模式切换：选中显字、未选中只图标', () => {
    const mode = between(page, "aria-label={t('agent.modeToggle')}", '{agentId ? (')
    expect(mode).toContain("{mode === 'build' ? <span>{t('mode.build')}</span> : null}")
    expect(mode).toContain("{mode === 'plan' ? <span>{t('mode.plan')}</span> : null}")
    expect(mode).toContain("aria-label={t('mode.build')}")
    expect(mode).toContain("aria-label={t('mode.plan')}")
    expect(mode).not.toContain('tier >=')
    expect(mode).not.toContain('MODE_ICON_ONLY_TIER')
    expect(page).not.toContain('MODE_ICON_ONLY_TIER')
  })

  it('未选中色是实色不是灰、无 token 透明度类', () => {
    const mode = between(page, "aria-label={t('agent.modeToggle')}", '{agentId ? (')
    expect(mode).toContain("'bg-primary/10 text-primary shadow-sm'")
    expect(mode).toContain("'text-primary'")
    expect(mode).toContain("'bg-warning/15 text-warning-foreground shadow-sm'")
    expect(mode).toContain("'text-warning-foreground'")
    expect(mode).not.toContain('muted-foreground')
    expect(mode).not.toMatch(/text-primary\/\d/)
    expect(mode).not.toMatch(/text-warning-foreground\/\d/)
    expect(mode).not.toMatch(/token\/\d+/)
    expect(page).not.toMatch(/token\/\d+/)
  })

  it('点击与 Tab 语义未动', () => {
    expect(page).toContain("onClick={() => onModeChange('build')}")
    expect(page).toContain("onClick={() => onModeChange('plan')}")
    expect(page).toContain("aria-pressed={mode === 'build'}")
    expect(page).toContain("aria-pressed={mode === 'plan'}")
    expect(page).toContain("event.key === 'Tab'")
    expect(page).toContain("onModeChange(mode === 'build' ? 'plan' : 'build')")
  })

  it('mic hidden 不渲染：整个麦克风槽被 mic !== hidden 包住', () => {
    expect(page).toContain("{mic !== 'hidden' ? (")
    const slot = between(page, "{mic !== 'hidden' ? (", "{action === 'stop' ? <StopButton")
    expect(slot).toContain('<MicButton')
    expect(slot).toContain("t('composer.voice.transcribing')")
    expect(slot).toContain("t('composer.voice.polishing')")
    expect(page).toContain("mic === 'idle' && micEnabled && !hasContent")
  })

  it('fit 阶梯没被改坏、contentKey 带 mode', () => {
    expect(composerFit).toContain('COMPOSER_FIT_MAX_TIER = 3')
    expect(composerFit).toContain('COMPOSER_FIT_TOLERANCE_PX = 0.5')
    expect(page).toContain("const MODE_GROUP_TIER_CLASS = ['shrink-0', 'shrink-0', 'shrink-0', 'min-w-0 shrink overflow-hidden']")
    const hook = between(page, 'useComposerFit<HTMLDivElement>(', ')')
    expect(hook).toContain('i18n.language')
    expect(hook).toContain('agentId ? 1 : 0')
    expect(hook).toContain('${mode}')
  })

  it('onMicClick 守卫只在 working / 不可发送时拦', () => {
    expect(page).toContain('if (working || !canSend)')
    expect(page).toContain('startVoice()')
    expect(page).toContain('joinDraft(')
    expect(page).toContain('<RecordingMeter')
    expect(page).toContain('voiceStageUi(')
  })

  it('录音条与听写链路未动', () => {
    expect(page).toContain('onCancel={cancelVoice}')
    expect(page).toContain("event.key === 'Escape'")
    expect(page).toContain('cancelVoice()')
    expect(page).toContain("variant={active ? 'destructive' : 'default'}")
    expect(page).toContain('<Square className="size-3.5" />')
    expect(page).toContain("t('composer.voice.tapToStop')")
  })

  it('指令菜单、更多选项、添加附件三个入口仍在', () => {
    expect(page).toContain('<InstructionsMenu')
    expect(page).toContain('<ComposerSettingsMenu')
    expect(page).toContain("aria-label={t('composer.instructions.title')}")
    expect(page).toContain("aria-label={t('composer.attach')}")
    expect(page).toContain('onClick={() => fileInputRef.current?.click()}')
    expect(page).toContain('COMPOSER_INSTRUCTIONS')
    expect(page).toContain("labelKey: 'composer.instructions.compact'")
  })
})

describe('composer attachments', () => {
  it('输入框上方是缩略图；AttachmentItem 是模块顶层组件且 hook 不在 .map 回调里', () => {
    expect(page).toMatch(/^function AttachmentItem\(/m)
    const attachMap = between(page, 'attachments.map(', '))}')
    expect(attachMap).toContain('<AttachmentItem')
    expect(attachMap).not.toContain('useWorkspaceMediaUrl(')
    expect(attachMap).not.toContain('<span')
    expect(page.match(/useWorkspaceMediaUrl\(/g)?.length ?? 0).toBe(1)
    const item = between(page, 'function AttachmentItem(', '\n// MicButton')
    expect(item).toContain('useWorkspaceMediaUrl(')
    expect(item).toContain('<img data-attachment-image=')
    expect(item).toContain('max-h-[160px]')
    expect(item).toContain('max-w-[160px]')
    expect(item).toContain('w-auto h-auto')
    expect(item).toContain("aria-label={t('composer.removeAttachment')}")
    expect(mediaUrl).toContain('URL.createObjectURL(')
    expect(mediaUrl).toContain('URL.revokeObjectURL(')
    expect(mediaUrl).toContain('cancelled = true')
    expect(mediaUrl).not.toContain('new Map')
  })

  it('选择器接受视频、视频条目含移除', () => {
    expect(page).toContain('accept={FILE_ACCEPT}')
    const item = between(page, 'function AttachmentItem(', '\n// MicButton')
    const urlAt = item.indexOf('const url = useWorkspaceMediaUrl(agentId, isImageMedia(item) ? item.url : undefined)')
    const branchAt = item.indexOf('if (isImageMedia(item))')
    expect(urlAt).toBeGreaterThanOrEqual(0)
    expect(branchAt).toBeGreaterThan(urlAt)
    expect(item).toContain('data-attachment-kind="video"')
    expect(item).toContain('<Film')
    expect(item).toContain('{item.filename}')
    expect(item).toContain("aria-label={t('composer.removeAttachment')}")
  })

  it('videoTooLarge 键与文案（两份 locale 同键同占位）', () => {
    expect(page).toContain("t('composer.videoTooLarge', { name:")
    expect(zh.composer.videoTooLarge).toContain('{{name}}')
    expect(zh.composer.videoTooLarge).toContain('50 MB')
    expect(en.composer.videoTooLarge).toContain('{{name}}')
    expect(en.composer.videoTooLarge).toContain('50 MB')
    const placeholders = (text: string) => [...text.matchAll(/\{\{([A-Za-z_][A-Za-z0-9_]*)\}\}/g)].map((m) => m[1]).sort()
    expect(placeholders(zh.composer.videoTooLarge)).toEqual(placeholders(en.composer.videoTooLarge))
    expect(zh.composer.attach).toBe('添加附件')
    expect(en.composer.attach).toBe('Add attachment')
    const uploadedAt = page.indexOf('await uploadFile(agentId, path, file)')
    const videoToastAt = page.indexOf("t('composer.videoTooLarge'")
    expect(videoToastAt).toBeGreaterThanOrEqual(0)
    const videoBlock = page.slice(videoToastAt, uploadedAt)
    expect(videoBlock).toContain('continue')
  })

  it('imageTooLarge 键仍被使用、原文未改', () => {
    expect(page).toContain("t('composer.imageTooLarge', { name:")
    expect(zh.composer.imageTooLarge).toBe('{{name}} 过大（最大 8 MB）')
    const uploadedAt = page.indexOf('await uploadFile(agentId, path, file)')
    const imageToastAt = page.indexOf("t('composer.imageTooLarge'")
    const imageBlock = page.slice(imageToastAt, uploadedAt)
    expect(imageBlock).toContain('continue')
  })

  it('发送 / 清空 / 回车换行未动', () => {
    expect(page).toContain('onSend(draft, mode, attachments)')
    expect(page).toContain("setDraft('')")
    expect(page).toContain('setAttachments([])')
    expect(page).toContain("event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing")
    expect(page).toContain("event.key === 'Enter'")
  })

  it('乐观消息不带占位文本', () => {
    expect(useAgent).not.toContain('mediaDisplay')
    expect(useAgent).not.toMatch(/content:\s*trimmed\s*\|\|/)
    expect(useAgent).toContain(
      "        content: trimmed,\n        streaming: false,\n        mode,\n        media: media.length > 0 ? media : undefined,\n        pending: true,",
    )
  })
})

describe('message media', () => {
  it('MessageMedia 在 data-user-message 内', () => {
    const bubble = between(messageList, 'data-user-message=""', '</div>')
    expect(bubble).toContain('<MessageMedia')
    expect(bubble).toContain('media={message.media}')
    expect(messageList).toContain('agentId={agentId}')
  })

  it('hook 不在 .map 回调里；图片缩略图 240px', () => {
    expect(messageMedia).toMatch(/^export function MessageMediaItem\(/m)
    const mapBlock = between(messageMedia, 'media.map(', '))}')
    expect(mapBlock).toContain('<MessageMediaItem')
    expect(mapBlock).not.toContain('useWorkspaceMediaUrl(')
    expect(messageMedia.match(/useWorkspaceMediaUrl\(/g)?.length ?? 0).toBe(1)
    expect(messageMedia).toContain('<img data-message-image=')
    expect(messageMedia).toContain('max-h-[240px]')
    expect(messageMedia).toContain('max-w-[240px]')
  })

  it('消息里的视频是就地播放器', () => {
    const item = messageMedia.slice(messageMedia.indexOf('export function MessageMediaItem('))
    expect(item).toContain('if (isImageMedia(item))')
    expect(item).toContain('<video')
    expect(item).toContain('controls')
    expect(item).toContain('preload="metadata"')
    expect(item).toContain('data-message-video=""')
    expect(item).toContain('max-h-[240px]')
    expect(item).toContain('max-w-full')
    expect(item).toContain('title={item.filename}')
    expect(item).toContain('{item.filename}')
    expect(messageMedia).toContain("variant !== 'chat'")
    expect(messageMedia).toContain('!media')
    expect(messageMedia).toContain('media.length === 0')
  })
})
