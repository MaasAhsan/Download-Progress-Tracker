// The terminal's bar, drawn cell by cell on its own frame clock.
import type { ClientModule } from 'claude-code'

import { drawBar } from './pixels'
import type { Look, Run } from './pixels'

type Props = { value: number | null; look: Look }
type Live = { target: number | null; shown: number | null }
type State = { frame: number; live: Live }

const FRAME_MS = 110
const MAX_PIXELS = 180

/** A row's runs as one colour a pixel. */
const flat = (runs: Run[]) => runs.flatMap(run => Array.from({ length: run.length }, () => run.color))

type Cell = { text: string; color?: string; backgroundColor?: string }

const cellsOf = (top: (string | null)[], bottom: (string | null)[]): Cell[] => {
  const cells: Cell[] = []
  top.forEach((upper, x) => {
    const lower = bottom[x]!
    const cell: Cell = upper === null
      ? lower === null ? { text: ' ' } : { text: '▄', color: lower }
      : { text: '▀', color: upper, ...(lower !== null && { backgroundColor: lower }) }
    const last = cells[cells.length - 1]
    const isSame = last !== undefined && last.text[0] === cell.text
      && last.color === cell.color && last.backgroundColor === cell.backgroundColor
    if (isSame) last.text += cell.text
    else cells.push(cell)
  })

  return cells
}

const Bar: ClientModule<Props, State> = (props, surface) => {
  const { Box, Text } = surface.elements
  let { state } = surface
  if (state === undefined) {
    const live: Live = { target: props.value, shown: props.value }
    state = { frame: 0, live }
    surface.setState(state)
    surface.every(FRAME_MS, () => {
      const now = surface.state
      const rests = !surface.isWindowFocused || surface.isMotionReduced
      if (now === undefined || rests) return
      const { target, shown } = now.live
      // Glide to each new figure in place of jumping to it.
      const next = target === null || shown === null ? target : shown + (target - shown) * 0.22
      surface.setState({ frame: now.frame + 1, live: { target, shown: next } })
    })
  }
  state.live.target = props.value

  const room = surface.columns || 60
  const columns = Math.max(8, Math.min(MAX_PIXELS, room))
  const isStill = props.look !== 'active' || surface.isMotionReduced
  const value = isStill ? props.value : state.live.shown
  const seconds = (state.frame * FRAME_MS) / 1000
  const frame = { columns, value, look: props.look, seconds }

  // A half block paints two pixels in one cell: four rows of them on two lines.
  const pixels = drawBar({ ...frame, rows: 4 }).map(flat)

  return (
    <Box flexDirection="column" backgroundColor="userMessageBackground" width={columns} height={2}>
      {[0, 2].map(y => (
        <Text wrap="truncate-end">
          {cellsOf(pixels[y]!, pixels[y + 1]!).map(({ text, ...paint }) => <Text {...paint}>{text}</Text>)}
        </Text>
      ))}
    </Box>
  )
}

export default Bar
