import { expect, mock, test } from 'claude-code/testing'

const BAND = {
  plugin: 'download-tracker',
  component: 'AbovePrompt',
  requestId: 'download-tracker',
  props: {
    hasSurvey: false, isCollapsed: false, isWorking: true, maxRows: 10, bodyColumns: 80,
    scroll: { offset: 0, bodyRows: 10 }, view: {},
  },
} as const

for (const ending of ['done', 'failed', 'denied'] as const) {
  test(`a curl download is drawn, then ${ending}`, async ($, on) => {
    const clock = mock.clock(on, { now: 1_000_000 })
    let size = -1
    on('session.id', () => ({ value: 's' }))
    on('session.cwd', () => ({ value: '/w' }))
    on('session.root', () => ({ value: '/w' }))
    on('env.get', () => ({ value: undefined }))
    on('fs.list', () => ({ value: [] }))
    on('fs.stat', (_, e) => {
      if (size < 0 || !e.path.endsWith('/w/big.zip')) throw new Error('failed: ENOENT')
      return { value: { kind: 'file', size, mtimeMs: size, isLink: false } }
    })
    on('http.fetch', () => ({ value: { status: 200, ok: true, headers: { 'content-length': '1000000' }, text: '' } }))
    on('ui.render', ($, e) => {
      const { Text } = $.ui.resolve(e)
      return <Text>engine</Text>
    })
    let settle = () => {}
    const held = new Promise<void>(resolve => { settle = resolve })
    on('tool.call', async () => {
      await held
      return ending === 'denied' ? { deny: 'no' } : ending === 'failed' ? { isError: true, result: 'x' } : { result: {} }
    })

    const ran = $.tool.call({ tool: 'Bash', command: 'curl -LO https://a.b/big.zip' })
    await clock.advance(2000)
    for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
      const quiet = await $.ui.mount({ ...BAND, surface })
      expect((await quiet.find({ type: 'Text' }))?.text).toBe('engine')
      await quiet.unmount()
    }

    if (ending !== 'denied') {
      size = 200_000
      await clock.advance(700)
      size = 400_000
      await clock.advance(1400)
      for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
        const ui = await $.ui.mount({ ...BAND, surface })
        const words = /big\.zip40%400 KB of 1\.0 MB · .*\/s · .* left/
        const band = await ui.find({ type: 'Box' })
        expect(band?.text ?? '').toMatch(words)
        await ui.unmount()
      }
      size = ending === 'done' ? 1_000_000 : 400_000
    }
    settle()
    await ran
    const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
    const row = (await ui.find({ type: 'Text' }))?.text ?? ''
    if (ending === 'denied') expect(row).toBe('engine')
    else expect(row).toBe('big.zip')
    if (ending !== 'denied') {
      expect((await ui.find({ type: 'Box' }))?.text ?? '').toMatch(ending === 'done' ? /big\.zipDone1\.0 MB in / : /big\.zipFailed400 KB in /)
    }
    await ui.unmount()

    await clock.advance(7000)
    const after = await $.ui.mount({ ...BAND, surface: 'desktop' })
    expect((await after.find({ type: 'Text' }))?.text).toBe('engine')
    await after.unmount()
  })
}

test('the terminal bar flows; elsewhere it is boxes of one height', async ($, on) => {
  mock.clock(on, { now: 9000 })
  const value = [{
    id: 'b', label: 'new.iso', status: 'active', received: 1e6, total: 2e6, fraction: 0.5, speed: 1e6,
    startedAt: 0, updatedAt: 9000, samples: [],
  }]
  on('state.get', (_, e) => ({
    value: e.key === 'items' ? { value: { shape: 'items-1', value }, version: 1 } : { value: undefined, version: 0 },
  }))
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  for (const surface of ['desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({ ...BAND, surface })
    expect(await ui.find({ type: 'Client' })).toBe(undefined)
    expect(await ui.find({ type: 'Svg' })).toBe(undefined)
    const boxes = await ui.findAll({ type: 'Box' })
    // Name, three rows of pixels, footer: these add up to what the opening grows to.
    const heights = new Set(boxes.map(box => box.props.height).filter(height => height !== undefined))
    expect([...heights]).toEqual([1.5, 0.4, 2])
    await ui.unmount()
  }
  for (const surface of ['terminal'] as const) {
    const ui = await $.ui.mount({ ...BAND, surface })
    await ui.resize({ columns: 200, rows: 1 })
    const seen = new Set<string>()
    let peak = 0
    for (let i = 0; i < 40; i++) {
      await ui.advance(440)
      const drawn = JSON.stringify(await ui.findAll({ in: 'bar-b' }))
      seen.add(drawn)
      peak = Math.max(peak, drawn.length)
    }
    expect(seen.size).toBeGreaterThan(35)
    expect(peak).toBeGreaterThan(500)
    await ui.unmount()
  }
})

test('outside the terminal the clock redraws the bar as it runs, then rests', async ($, on) => {
  const clock = mock.clock(on, { now: 1_000_000 })
  let size = 0
  on('session.id', () => ({ value: 's' }))
  on('session.cwd', () => ({ value: '/w' }))
  on('session.root', () => ({ value: '/w' }))
  on('env.get', () => ({ value: undefined }))
  on('fs.list', () => ({ value: [] }))
  on('fs.stat', () => ({ value: { kind: 'file', size, mtimeMs: size, isLink: false } }))
  on('http.fetch', () => ({ value: { status: 200, ok: true, headers: { 'content-length': '1000' }, text: '' } }))
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  let settle = () => {}
  const held = new Promise<void>(resolve => { settle = resolve })
  on('tool.call', async () => {
    await held
    return { result: {} }
  })
  const ran = $.tool.call({ tool: 'Bash', command: 'curl -O https://a.b/slow.bin' })
  await clock.settle()
  size = 700
  await clock.advance(1400)
  const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  const colors = async () => JSON.stringify((await ui.findAll({ type: 'Box' })).map(box => box.props))
  const seen = new Set<string>()
  for (let i = 0; i < 20; i++) {
    await clock.advance(200)
    seen.add(await colors())
  }
  expect(seen.size).toBeGreaterThan(17)
  settle()
  await ran
  await clock.advance(6000)
  const rest = await colors()
  await clock.advance(2000)
  expect(await colors()).toBe(rest)
  await ui.unmount()
})

test('the band opens, closes at the end, and closes on Hide', async ($, on) => {
  const clock = mock.clock(on, { now: 100_000 })
  let item = { id: 'b', label: 'new.iso', status: 'active', received: 1, total: 2, fraction: 0.5, speed: 1, startedAt: 100_000, updatedAt: 100_000, samples: [] }
  let hid = 0
  on('state.get', (_, e) => ({
    value: e.key === 'items' ? { value: { shape: 'items-1', value: [item] }, version: 1 }
      : { value: e.key === 'hiddenAt' ? hid : undefined, version: 1 },
  }))
  on('state.set', (_, e) => {
    if (e.key === 'hiddenAt') hid = Number(e.value)
    return { value: { isSet: true, version: 2 } }
  })
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  /** The row's height now: undefined once it is whole, -1 when it is gone. */
  const height = async () => {
    const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
    const row = await ui.find({ key: 'b' })
    await ui.unmount()
    return row === undefined ? -1 : (row.props.height as number | undefined)
  }
  const track = async (steps: number) => {
    const seen: number[] = []
    for (let i = 0; i < steps; i++) {
      seen.push((await height()) ?? 2.7)
      await clock.advance(100)
    }
    return seen
  }
  const opening = await track(9)
  expect(opening[0]).toBe(0)
  expect(opening[8]).toBe(2.7)
  expect(opening.every((h, i) => i === 0 || (h >= opening[i - 1]! && h - opening[i - 1]! < 0.9))).toBe(true)

  const ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  await ui.press({ key: 'hide' })
  await ui.unmount()
  expect(hid).toBe(clock.now())
  const hiding = await track(12)
  expect(hiding[0]).toBe(2.7)
  expect(hiding[11]).toBe(-1)
  expect(hiding.filter(h => h > 0 && h < 2.7).length).toBeGreaterThan(2)

  hid = 0
  item = { ...item, status: 'done', fraction: 1, updatedAt: clock.now() }
  await clock.advance(4400)
  const closing = await track(13)
  expect(closing[0]).toBe(2.7)
  expect(closing[12]).toBe(-1)
  expect(closing.filter(h => h > 0 && h < 2.7).length).toBeGreaterThan(2)
})

test('several downloads share one footer', async ($, on) => {
  mock.clock(on, { now: 9000 })
  const value = [1, 2, 3, 4].map(n => ({
    id: `d${n}`, label: `part-${n}.zip`, status: 'active', received: 5e5, total: 1e6, fraction: 0.5, speed: 1e5,
    startedAt: 0, updatedAt: 9000, samples: [],
  }))
  on('state.get', (_, e) => ({
    value: e.key === 'items' ? { value: { shape: 'items-1', value }, version: 1 } : { value: undefined, version: 0 },
  }))
  for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({ ...BAND, surface })
    const words = (await ui.find({ type: 'Box' }))?.text ?? ''
    expect(words).toMatch(/3 of 4 downloads · 400 KB\/s/)
    expect(words).toMatch(/part-4\.zip500 KB of 1\.0 MB.* left50%/)
    expect(words.includes('part-1.zip')).toBe(false)
    expect(await ui.findAll({ type: 'Button' })).toHaveLength(2)
    await ui.unmount()
  }
})

for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) test(`every percent draws on ${surface}`, async ($, on) => {
  mock.clock(on, { now: 9000 })
  let fraction = 0
  on('state.get', (_, e) => ({
    value: e.key === 'items'
      ? { value: { shape: 'items-1', value: [{
          id: 'b', label: 'new.iso', status: 'active', received: 1, total: 1000, fraction, speed: 1,
          startedAt: 0, updatedAt: 9000, samples: [],
        }] }, version: 1 }
      : { value: undefined, version: 0 },
  }))
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  for (let step = 0; step <= 211; step++) {
    fraction = Math.min(1, step / 211)
    const ui = await $.ui.mount({ ...BAND, surface })
    expect((await ui.find({ type: 'Text' }))?.text).toBe('new.iso')
    await ui.unmount()
  }
})

test('/downloads draws the pane on every surface', async ($, on) => {
  const base = { status: 'done', fraction: 1, speed: null, startedAt: 0, updatedAt: 4000, samples: [] }
  const value = [
    { ...base, id: 'a', label: 'old.iso', received: 5_000_000, total: 5_000_000 },
    { ...base, id: 'b', label: 'new.iso', status: 'active', received: 1e6, total: 2e6, fraction: 0.5, speed: 1e6, samples: [1, 5, 9] },
  ]
  mock.clock(on, { now: 9000 })
  on('state.get', (_, e) => ({
    value: e.key === 'items' ? { value: { shape: 'items-1', value }, version: 1 } : { value: undefined, version: 0 },
  }))
  for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({
      plugin: 'download-tracker', component: 'Pane', requestId: 'downloads', surface,
      props: { title: 'Downloads', isFocused: false, bodyColumns: 40, placement: 'dock', scroll: { offset: 0, bodyRows: 20 }, view: {} },
    })
    const tree = JSON.stringify(await ui.find({ type: 'Box' }))
    expect(tree).toMatch(/new\.iso.*50%1\.0 MB of 2\.0 MB · 1\.0 MB\/s · 1s left/)
    expect(tree).toMatch(/old\.iso5\.0 MB in 4s/)
    await ui.unmount()
  }
})
