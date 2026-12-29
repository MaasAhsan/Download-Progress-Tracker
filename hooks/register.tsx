import { atom, read, update } from 'claude-code'
import type { ElementTable, EngineInterface, Register, RenderElement, RenderSurface } from 'claude-code'

import type { Download, DownloadStatus } from '../types'
import { formatBytes, formatTime, nameOf, readOutput, sparkline, targetsOf } from './parse'
import type { Reading, Target } from './parse'
import { drawBar, ease, TROUGH } from './pixels'

const PANE = 'downloads'
const TICK_MS = 700
/** One step of the animation: about as often as an app redraws. */
const BEAT_MS = 100
const ENTER_MS = 900
const LEAVE_MS = 1000
const TURN_MS = 900
/** How long a finished row stays above the prompt. */
const LINGER_MS = 5500
/** A background download silent this long is taken as over. */
const ABANDON_MS = 15 * 60_000
const TOAST_AFTER_MS = 20_000
const TAIL_BYTES = 8192
/** A pixel's height in rows of text: about as tall as a percent is wide. */
const PIXEL_ROWS = 0.4
/** Heights in rows of text. Words sit in the middle of theirs, which sets the space around the bar. */
const ROOM = { between: 0.5, head: 1.5, bar: PIXEL_ROWS * 3, foot: 2 }
const TERMINAL_ROOM = { between: 0, head: 1, bar: 2, foot: 1 }
const MAX_ROWS = 3
const MAX_KEPT = 40

const items = atom({ plugin: 'download-tracker', key: 'items' } as const, [], { shape: 'items-1' })
/** When Hide was pressed; 0 while the band shows. */
const hiddenAt = atom({ plugin: 'download-tracker', key: 'hiddenAt' } as const, 0)
/** The animation's own clock: a write redraws the bars that read it. */
const beat = atom({ plugin: 'download-tracker', key: 'beat' } as const, 0)

type Tracked = {
  target: Target
  item: Download
  /** Size and time the file had before the command ran. */
  before: { size: number; mtimeMs: number } | null
  isShown: boolean
  hasAskedSize: boolean
  isOver: boolean
}

type Call = {
  id: string
  startedAt: number
  tracked: Tracked[]
  isKnownDownload: boolean
  output?: string
  /** Output files that were there before the command ran. */
  earlier: ReadonlySet<string>
  taskId?: string
  lastChangeAt: number
}

const calls = new Map<string, Call>()
const finished: Download[] = []
let tasksFolder: string | undefined
let timer: { cancel: () => void } | undefined
let isTicking = false
let animation: { cancel: () => void } | undefined
let isBeating = false
/** New figures wait here for the next beat, so they don't add a redraw of their own. */
let hasNews = false

const stat = ($: EngineInterface, path: string) => $.fs.stat(path).catch(() => null)

/** Where the engine keeps the live output of running shell commands. */
const findTasksFolder = async ($: EngineInterface) => {
  if (tasksFolder !== undefined) return tasksFolder
  const [id, root, own, temp, winTemp] = await Promise.all([
    $.session.id(),
    $.session.root(),
    $.env.get('CLAUDE_CODE_TMPDIR'),
    $.env.get('TMPDIR'),
    $.env.get('TEMP'),
  ])
  const slug = root.replace(/[^a-zA-Z0-9]/g, '-')
  for (const base of new Set([own, '/tmp', '/private/tmp', temp, winTemp])) {
    if (!base) continue
    const entries = await $.fs.list(base).catch(() => [])
    for (const entry of entries) {
      if (entry.kind !== 'dir' || !/^claude(-\d+)?$/.test(entry.name)) continue
      const folder = `${base.replace(/[\\/]+$/, '')}/${entry.name}/${slug}/${id}/tasks`
      if ((await stat($, folder))?.kind === 'dir') return (tasksFolder = folder)
    }
  }

  return undefined
}

const outputsIn = async ($: EngineInterface) => {
  const folder = await findTasksFolder($)
  if (folder === undefined) return []
  const entries = await $.fs.list(folder).catch(() => [])

  return entries
    .filter(entry => entry.kind === 'file' && entry.name.endsWith('.output'))
    .map(entry => `${folder}/${entry.name}`)
}

const newItem = (id: string, label: string, now: number): Download => ({
  id, label, status: 'active', received: null, total: null, fraction: null,
  speed: null, startedAt: now, updatedAt: now, samples: [],
})

const newTracked = (target: Target, id: string, now: number): Tracked => ({
  target, item: newItem(id, target.label, now), before: null,
  isShown: false, hasAskedSize: false, isOver: false,
})

const publish = async ($: EngineInterface) => {
  const active = [...calls.values()]
    .flatMap(call => call.tracked)
    .filter(one => one.isShown && !one.isOver)
    .map(one => ({ ...one.item, samples: [...one.item.samples] }))
  await update($, items, () => [...finished, ...active])
}

const finish = ($: EngineInterface, one: Tracked, status: DownloadStatus, now: number) => {
  if (one.isOver) return
  one.isOver = true
  if (!one.isShown) return
  const { item } = one
  item.status = status
  item.speed = null
  if (status === 'done') {
    item.fraction = 1
    if (item.total !== null) item.received = Math.max(item.received ?? 0, item.total)
  }
  const tookMs = now - item.startedAt
  item.updatedAt = now
  finished.push({ ...item })
  finished.splice(0, Math.max(0, finished.length - MAX_KEPT))
  if (tookMs >= TOAST_AFTER_MS) {
    $.ui.toast(
      status === 'done'
        ? `Downloaded ${item.label} in ${formatTime(tookMs / 1000)}`
        : `Download failed: ${item.label}`,
    )
  }
  // Redraw once more when the finished row is due to leave.
  $.clock.after(LINGER_MS + 100, () => publish($))
}

const setReceived = (call: Call, one: Tracked, received: number, now: number) => {
  const { item } = one
  const seconds = (now - item.updatedAt) / 1000
  const gained = received - (item.received ?? 0)
  if (gained !== 0) call.lastChangeAt = now
  if (item.received !== null && seconds > 0) {
    const instant = Math.max(0, gained / seconds)
    item.speed = item.speed === null ? instant : item.speed * 0.6 + instant * 0.4
  }
  item.received = received
  item.updatedAt = now
}

const sample = (item: Download) => {
  if (item.speed !== null) item.samples = [...item.samples, Math.round(item.speed)].slice(-24)
}

const sizeByHead = async ($: EngineInterface, url: string) => {
  const answer = await $.http
    .fetch(url, { method: 'HEAD', headers: { 'accept-encoding': 'identity' }, timeoutMs: 8000 })
    .catch(() => null)
  const isPlain = answer?.ok === true && !answer.headers['content-encoding']

  return isPlain ? Number(answer.headers['content-length']) : 0
}

/** Some servers leave the size off a HEAD: one byte's range names it. */
const sizeByRange = async ($: EngineInterface, url: string) => {
  const headers = { range: 'bytes=0-0', 'accept-encoding': 'identity' }
  const reply = $.http.stream(url, { headers, timeoutMs: 8000 }, { as: 'bytes' })
  for await (const { base64 } of reply) {
    // The server ignored the range and is sending it all: leaving stops it.
    if ((base64?.length ?? 0) > 4) return 0
  }
  const { headers: got } = await reply.result

  return Number(/\/(\d+)$/.exec(got['content-range'] ?? '')?.[1] ?? 0)
}

const askSize = async ($: EngineInterface, one: Tracked) => {
  const { url } = one.target
  if (one.hasAskedSize || url === undefined || !/^https?:/i.test(url)) return
  one.hasAskedSize = true
  const size = (await sizeByHead($, url)) || (await sizeByRange($, url).catch(() => 0))
  if (size > 0) one.item.total ??= size
}

/** A file on disk: how much of it is there. */
const followFile = async ($: EngineInterface, call: Call, one: Tracked, now: number) => {
  const { path, kind } = one.target
  if (path === undefined) return
  let size: number
  if (kind === 'git') {
    const packs = await $.fs.list(`${path}/.git/objects/pack`).catch(() => null)
    if (packs === null) return
    size = packs.reduce((sum, entry) => sum + entry.size, 0)
  } else {
    const seen = await stat($, path)
    if (seen?.kind !== 'file') return
    const isUntouched = one.before !== null
      && one.before.size === seen.size && one.before.mtimeMs === seen.mtimeMs
    if (isUntouched) return
    size = seen.size
  }
  if (!one.isShown) {
    one.isShown = true
    one.item.startedAt = now
    one.item.updatedAt = now
    call.lastChangeAt = now
    void askSize($, one)
  }
  setReceived(call, one, size, now)
  const { total } = one.item
  if (total !== null && size > total) {
    one.item.total = null
    one.item.fraction = null
  } else if (total !== null) {
    one.item.fraction = size / total
  }
  sample(one.item)
  if (total !== null && size === total) finish($, one, 'done', now)
}

const applyReading = (call: Call, one: Tracked, reading: Reading, now: number) => {
  const { item } = one
  const hasMoved = (reading.fraction ?? null) !== item.fraction
    || (reading.received !== undefined && reading.received !== item.received)
  if (hasMoved) call.lastChangeAt = now
  item.fraction = reading.fraction ?? null
  item.received = reading.received ?? item.received
  item.total = reading.total ?? item.total
  item.speed = reading.speed ?? null
  item.updatedAt = now
  sample(item)
}

/** The command's own words: a percent, a size, a speed. */
const followOutput = async ($: EngineInterface, call: Call, now: number) => {
  if (call.output === undefined) return
  const seen = await stat($, call.output)
  if (seen === null || seen.size === 0) return
  const offset = Math.max(0, seen.size - TAIL_BYTES)
  const tail = await $.fs.read(call.output, { offset, length: TAIL_BYTES }).catch(() => '')
  const reading = readOutput(tail)
  if (reading === undefined) return

  if (!call.isKnownDownload && call.tracked.length === 0) {
    // A script we don't know: only a percent with a byte rate looks like a download.
    if (reading.fraction === undefined || reading.speed === undefined) return
    const link = /https?:\/\/[^\s"'<>]+/.exec(tail)?.[0]
    const label = (link && nameOf(link)) || 'Download'
    call.tracked.push({ ...newTracked({ label, kind: 'output' }, `${call.id}:0`, now), isShown: true })
  }
  const live = call.tracked.filter(one => !one.isOver)
  const byOutput = live.find(one => one.target.kind === 'output')
  if (byOutput !== undefined) {
    applyReading(call, byOutput, reading, now)

    return
  }
  // A file is measured on disk; the output only adds a total the server did not give.
  const shown = live.filter(one => one.isShown && one.target.kind === 'file')
  const only = shown.length === 1 ? shown[0] : undefined
  if (only !== undefined && only.item.total === null && reading.fraction !== undefined) {
    only.item.fraction = reading.fraction
    if (reading.fraction >= 1) finish($, only, 'done', now)
  }
}

const matchOutputs = async ($: EngineInterface) => {
  const waiting = [...calls.values()].filter(call => call.output === undefined)
  if (waiting.length === 0) return
  const taken = new Set([...calls.values()].map(call => call.output))
  const files = (await outputsIn($)).filter(file => !taken.has(file))
  for (const call of waiting) {
    const fresh = files.filter(file => !call.earlier.has(file))
    // With several commands starting at once nothing says whose file is whose.
    if (fresh.length === 1 && waiting.length === 1) call.output = fresh[0]
  }
}

const tick = async ($: EngineInterface) => {
  if (isTicking) return
  isTicking = true
  try {
    const now = await $.clock.now()
    await matchOutputs($)
    for (const call of [...calls.values()]) {
      for (const one of call.tracked) {
        if (one.isOver) continue
        if (one.target.kind !== 'output') await followFile($, call, one, now)
        else if (!one.isShown) {
          // The command may still wait for a yes: its output file says it runs.
          const isRunning = call.output !== undefined || call.taskId !== undefined
            || tasksFolder === undefined
          if (isRunning && now - call.startedAt > 1200) {
            one.isShown = true
            one.item.startedAt = now
          }
        }
      }
      await followOutput($, call, now)
      const isAbandoned = call.taskId !== undefined && now - call.lastChangeAt > ABANDON_MS
      if (isAbandoned) endCall($, call, 'done', now)
    }
    if (animation === undefined) await publish($)
    else hasNews = true
  } finally {
    isTicking = false
  }
  if (calls.size === 0) {
    timer?.cancel()
    timer = undefined
  }
}

const endCall = ($: EngineInterface, call: Call, status: DownloadStatus, now: number) => {
  for (const one of call.tracked) finish($, one, status, now)
  calls.delete(call.id)
}

/** What each bar shows now, on its way to the figure it was last given. */
const shown = new Map<string, number>()

/** Where a file has got to by now, a little past its last reading. */
const aimOf = (item: Download, now: number): number => {
  const { fraction, speed, total, status } = item
  if (fraction === null || status !== 'active' || speed === null || total === null) return fraction ?? 0
  const since = Math.min(now - item.updatedAt, TICK_MS * 1.5) / 1000

  return Math.max(fraction, Math.min(0.995, fraction + (speed * since) / total))
}

const glide = (now: number) => {
  const live = [...calls.values()].flatMap(call => call.tracked.map(one => one.item))
  const known = new Set<string>()
  for (const item of [...finished.slice(-MAX_ROWS * 2), ...live]) {
    known.add(item.id)
    if (item.fraction === null) continue
    const at = shown.get(item.id) ?? 0
    const aim = aimOf(item, now)
    // A small step back is only a guess corrected: wait there for the file to catch up.
    const isGuess = item.status === 'active' && aim < at && at - aim < 0.05
    const next = isGuess ? at : at + (aim - at) * 0.22
    shown.set(item.id, Math.abs(aim - next) < 0.001 ? aim : next)
  }
  for (const id of shown.keys()) if (!known.has(id)) shown.delete(id)
}

const animate = async ($: EngineInterface) => {
  if (isBeating) return
  isBeating = true
  try {
    const now = await $.clock.now()
    glide(now)
    if (hasNews) {
      hasNews = false
      await publish($)
    }
    const hid = await read($, hiddenAt)
    const isAway = hid > 0 && now - hid > LEAVE_MS + BEAT_MS
    const isMoving = [...calls.values()].some(call => call.tracked.some(one => one.isShown && !one.isOver))
      || finished.some(item => now - item.updatedAt < LINGER_MS + BEAT_MS)
    if (isMoving && !isAway) await update($, beat, n => n + 1)
    else if (!isMoving && calls.size === 0) {
      animation?.cancel()
      animation = undefined
    }
  } finally {
    isBeating = false
  }
}

const watch = ($: EngineInterface) => {
  animation ??= $.clock.every(BEAT_MS, () => animate($).catch(() => undefined))
  timer ??= $.clock.every(TICK_MS, () => tick($).catch(() => undefined))
}

const begin = async ($: EngineInterface, id: string, command: string) => {
  const [now, cwd, home, winHome] = await Promise.all([
    $.clock.now(), $.session.cwd(), $.env.get('HOME'), $.env.get('USERPROFILE'),
  ])
  const targets = targetsOf(command, cwd, home ?? winHome ?? '')
  const tracked = targets.map((target, at) => newTracked(target, `${id}:${at}`, now))
  for (const one of tracked) {
    if (one.target.kind !== 'file' || one.target.path === undefined) continue
    const seen = await stat($, one.target.path)
    if (seen !== null) one.before = { size: seen.size, mtimeMs: seen.mtimeMs }
  }
  const call: Call = {
    id, startedAt: now, tracked, isKnownDownload: targets.length > 0,
    earlier: new Set(await outputsIn($)), lastChangeAt: now,
  }
  // Hide lasts for the batch it was pressed on.
  if (calls.size === 0 && tracked.length > 0) await update($, hiddenAt, () => 0)
  calls.set(id, call)
  watch($)

  return call
}

/** The one figure to read first. */
const headline = (item: Download): string => {
  if (item.status !== 'active') return item.status === 'done' ? 'Done' : 'Failed'

  return item.fraction === null ? 'Downloading' : `${Math.floor(item.fraction * 100)}%`
}

/** The rest: amount, speed, time. */
const figures = (item: Download): string => {
  const { received, total, speed } = item
  if (item.status !== 'active') {
    const took = formatTime((item.updatedAt - item.startedAt) / 1000)

    return received === null ? took : `${formatBytes(received)} in ${took}`
  }
  const amount = received === null
    ? total === null ? null : formatBytes(total)
    : total === null ? formatBytes(received) : `${formatBytes(received)} of ${formatBytes(total)}`
  const hasEnd = received !== null && total !== null && (speed ?? 0) > 1

  return [
    amount,
    speed === null ? null : `${formatBytes(speed)}/s`,
    hasEnd ? `${formatTime((total - received) / speed!)} left` : null,
  ].filter(Boolean).join(' · ')
}

/** Several at once, in one line. */
const summary = (live: Download[], drawn: number): string => {
  const speed = live.reduce((sum, item) => sum + (item.speed ?? 0), 0)

  return [
    drawn < live.length ? `${drawn} of ${live.length} downloads` : `${live.length} downloads`,
    speed > 0 ? `${formatBytes(speed)}/s` : null,
  ].filter(Boolean).join(' · ')
}

const colorOf = (item: Download) =>
  item.status === 'done' ? 'success' : 'error'

/** How much of a row is there: it opens, stays, and leaves again. */
const presenceOf = (item: Download, now: number, hid: number): { open: number; ink: number } => {
  const entered = ease((now - item.startedAt) / ENTER_MS)
  const goesAt = item.status === 'active' ? Infinity : item.updatedAt + LINGER_MS - LEAVE_MS
  const leftAt = hid > 0 ? Math.min(hid, goesAt) : goesAt
  const gone = Math.max(0, (now - leftAt) / LEAVE_MS)

  // The pixels go first, then the room they stood in closes.
  return { open: Math.min(entered, 1 - ease((gone - 0.35) / 0.65)), ink: 1 - ease(gone / 0.6) }
}

const roomOf = (surface: RenderSurface) => (surface === 'terminal' ? TERMINAL_ROOM : ROOM)

/** The band opens as one curtain: the rows come first, then the footer; it closes the other way. */
const curtain = (open: number, rows: number, foot: number) => {
  const drawn = open * (rows + foot)

  return { rows: Math.min(1, drawn / rows), foot: Math.min(1, Math.max(0, (drawn - rows) / foot)) }
}

/** A height part open, or none once it is: what it holds then sets it, to the same figure. */
const heightOf = (rows: number, open: number, surface: RenderSurface) =>
  open >= 1 ? {} : { height: surface === 'terminal' ? Math.round(rows * open) : Math.round(rows * open * 100) / 100 }

/** One download: its name, a figure at the right, and the pixel bar. */
const drawRow = (
  table: ElementTable,
  surface: RenderSurface,
  item: Download,
  now: number,
  presence = { open: 1, ink: 1 },
  /** One of several: it carries its own figures, and room above it. */
  place?: { isFirst: boolean },
): RenderElement => {
  const value = item.fraction ?? (item.status === 'failed' ? 1 : null)
  const { Box, Text } = table
  let bar: RenderElement
  if ('Client' in table && surface === 'terminal') {
    const { Client } = table
    bar = (
      <Client
        key={`bar-${item.id}`}
        module="./bar.tsx"
        width="100%"
        height={2}
        props={{ value, look: item.status }}
      />
    )
  } else {
    // A pixel is a whole percent wide: the engine refuses a part of one.
    const percent = surface === 'mobile' ? 2 : 1
    const seconds = (now - item.startedAt) / 1000
    const rows = drawBar({
      columns: 100 / percent,
      rows: 3,
      value: value === null ? null : shown.get(item.id) ?? value,
      look: item.status,
      seconds,
      turned: item.status === 'active' ? 0 : (now - item.updatedAt) / TURN_MS,
      presence: presence.ink,
      trough: TROUGH,
    })
    bar = (
      <Box flexDirection="column" width="100%" backgroundColor={TROUGH}>
        {rows.map(runs => (
          <Box width="100%" height={PIXEL_ROWS}>
            {runs.map(run => (
              <Box
                width={`${run.length * percent}%`}
                height={PIXEL_ROWS}
                flexShrink={0}
                {...(run.color !== null && { backgroundColor: run.color })}
              />
            ))}
          </Box>
        ))}
      </Box>
    )
  }

  const room = roomOf(surface)
  const above = place === undefined || place.isFirst ? 0 : room.between
  const rest = place === undefined ? '' : figures(item)

  return (
    <Box
      key={item.id}
      flexDirection="column"
      flexShrink={0}
      width="100%"
      overflow="hidden"
      {...heightOf(above + room.head + room.bar, presence.open, surface)}
    >
      {above > 0 && <Box height={above} flexShrink={0} />}
      <Box height={room.head} flexShrink={0} alignItems="center" justifyContent="space-between" gap="md">
        <Text bold wrap="truncate-end">{item.label}</Text>
        <Box flexShrink={0} gap="sm">
          {rest !== '' && <Text dimColor>{rest}</Text>}
          <Text {...(item.status === 'active' ? {} : { color: colorOf(item) })}>{headline(item)}</Text>
        </Box>
      </Box>
      {bar}
    </Box>
  )
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    await $.command.register({ name: 'downloads', description: 'Show live and finished downloads' })
    // A reload starts with no commands in hand: what was mid-way can't be followed.
    const kept = (await read($, items)).filter(item => item.status !== 'active')
    finished.push(...kept)
    await update($, items, () => kept)

    return next(e)
  })

  on('command.run', { command: 'downloads' }, async $ => {
    await update($, hiddenAt, () => 0)
    await $.ui.open({ id: PANE, title: 'Downloads' })

    return { text: 'Downloads pane opened.' }
  })

  on('tool.call', async ($, e, next) => {
    const name: string = e.tool
    if (name !== 'Bash' && name !== 'PowerShell') return next(e)
    const { command } = e as unknown as { command: string }
    // The tracker only watches: a fault in it never holds the command.
    const call = await begin($, e.tool_use_id, command).catch(() => undefined)
    let ran: Awaited<ReturnType<typeof next>>
    try {
      ran = await next(e)
    } catch (error) {
      calls.delete(e.tool_use_id)
      throw error
    }
    if (call === undefined) return ran

    const result = ran.result as
      | { backgroundTaskId?: string; backgroundOutputPath?: string }
      | undefined
    const taskId = result?.backgroundTaskId
    if (taskId !== undefined && ran.isError !== true) {
      call.taskId = taskId
      call.output = result?.backgroundOutputPath ?? call.output

      return ran
    }

    const now = await $.clock.now()
    if (ran.deny !== undefined) calls.delete(call.id)
    else {
      for (const one of call.tracked) {
        if (one.isShown && !one.isOver) await followFile($, call, one, now)
      }
      endCall($, call, ran.isError === true ? 'failed' : 'done', now)
    }
    await publish($)

    return ran
  })

  // A background command reports its end as a notification.
  on('prompt.submit', async ($, e, next) => {
    if (e.origin?.kind === 'task-notification') {
      for (const call of [...calls.values()]) {
        const isOurs = call.taskId !== undefined && e.text.includes(call.taskId)
        if (!isOurs) continue
        const hasFailed = /<status>(failed|killed|stopped)<\/status>/.test(e.text)
        endCall($, call, hasFailed ? 'failed' : 'done', await $.clock.now())
        await publish($)
      }
    }

    return next(e)
  })

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    const list = await read($, items)
    const hid = await read($, hiddenAt)
    if (e.props.hasSurvey || list.length === 0) return next(e)
    await read($, beat)
    const now = await $.clock.now()
    const live = list.filter(item => item.status === 'active' || now - item.updatedAt < LINGER_MS)
    if (live.length === 0 || (hid > 0 && now - hid >= LEAVE_MS)) return next(e)

    const table = $.ui.resolve(e)
    const { Box, Button, Text } = table
    const rows = live.slice(-MAX_ROWS)
    const presences = rows.map(item => presenceOf(item, now, hid))
    const widest = Math.max(...presences.map(one => one.open))

    const only = live.length === 1 ? rows[0] : undefined
    const room = roomOf(e.surface)

    return (
      <Box flexDirection="column" width="100%">
        {rows.map((item, at) => {
          const { open, ink } = presences[at]!
          const presence = { open: curtain(open, room.head + room.bar, room.foot).rows, ink }

          return drawRow(table, e.surface, item, now, presence, only === undefined ? { isFirst: at === 0 } : undefined)
        })}
        <Box flexShrink={0} width="100%" overflow="hidden" {...heightOf(room.foot, curtain(widest, room.head + room.bar, room.foot).foot, e.surface)}>
          <Box width="100%" height={room.foot} flexShrink={0} alignItems="center" justifyContent="space-between" gap="md">
            <Text dimColor wrap="truncate-end">
              {only === undefined ? summary(live, rows.length) : figures(only)}
            </Text>
            <Box gap="xs" flexShrink={0}>
              <Button key="open" label="Details" onPress={() => $.ui.open({ id: PANE, title: 'Downloads' })} />
              <Button
                key="hide"
                label="Hide"
                onPress={async () => {
                  const at = await $.clock.now()
                  await update($, hiddenAt, () => at)
                }}
              />
            </Box>
          </Box>
        </Box>
      </Box>
    )
  })

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    const table = $.ui.resolve(e)
    const { Box, Button, Text } = table
    const list = await read($, items)
    const now = await $.clock.now()
    if (list.some(item => item.status === 'active')) await read($, beat)
    const active = list.filter(item => item.status === 'active')
    const past = list.filter(item => item.status !== 'active').reverse()
    const sum = past.reduce((all, item) => all + (item.status === 'done' ? item.received ?? 0 : 0), 0)

    return (
      <Box flexDirection="column" gap="md">
        {list.length === 0 && <Text dimColor>Nothing downloaded yet this session.</Text>}
        {active.map(item => (
          <Box key={`live-${item.id}`} flexDirection="column">
            {drawRow(table, e.surface, item, now)}
            <Box height={roomOf(e.surface).head} alignItems="center" justifyContent="space-between" gap="md">
              <Text dimColor wrap="truncate-end">{figures(item)}</Text>
              {item.samples.length > 1 && (
                <Box mono flexShrink={0}>
                  <Text color="#00a8fa">{sparkline(item.samples)}</Text>
                </Box>
              )}
            </Box>
          </Box>
        ))}
        {past.length > 0 && (
          <Box flexDirection="column" gap="xs">
            <Box alignItems="center" justifyContent="space-between" gap="md">
              <Text bold>Finished{sum > 0 ? ` · ${formatBytes(sum)}` : ''}</Text>
              <Button
                key="clear"
                label="Clear"
                onPress={async () => {
                  finished.length = 0
                  await publish($)
                }}
              />
            </Box>
            {past.map(item => (
              <Box key={item.id} justifyContent="space-between" gap="md">
                <Box gap="xs">
                  <Text color={colorOf(item)}>{item.status === 'done' ? '✓' : '✗'}</Text>
                  <Text wrap="truncate-end">{item.label}</Text>
                </Box>
                <Box flexShrink={0}>
                  <Text dimColor>{figures(item)}</Text>
                </Box>
              </Box>
            ))}
          </Box>
        )}
      </Box>
    )
  })
}
