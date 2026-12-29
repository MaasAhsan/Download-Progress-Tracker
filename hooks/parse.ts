// Pure text work: which commands download, where to, and what their output says.

export type Target = {
  label: string
  /** A file that grows, or a clone's folder; absent when only output can tell. */
  path?: string
  kind: 'file' | 'git' | 'output'
  url?: string
}

type Segment = { words: string[]; redirect?: string; isPiped: boolean }

export const split = (command: string): Segment[] => {
  const segments: Segment[] = []
  let words: string[] = []
  let word: string | null = null
  let redirect: string | undefined
  let wantsRedirect = false

  const endWord = () => {
    if (word === null) return
    if (wantsRedirect) {
      redirect = word
      wantsRedirect = false
    } else {
      words.push(word)
    }
    word = null
  }
  const endSegment = (isPiped: boolean) => {
    endWord()
    if (words.length > 0) {
      segments.push({ words, isPiped, ...(redirect !== undefined && { redirect }) })
    }
    words = []
    redirect = undefined
    wantsRedirect = false
  }

  for (let i = 0; i < command.length; i++) {
    const c = command[i]!
    const following = command[i + 1]

    if (c === "'" || c === '"') {
      word ??= ''
      for (i++; i < command.length && command[i] !== c; i++) {
        const isEscape = c === '"' && command[i] === '\\' && /["\\$`]/.test(command[i + 1] ?? '')
        if (isEscape) i++
        word += command[i]
      }
    } else if (c === '\\' && following === '\n') {
      i++
    } else if (c === '\\' && following !== undefined && /[\s"'\\&|;<>()$]/.test(following)) {
      word = (word ?? '') + following
      i++
    } else if (c === '#' && word === null) {
      while (i + 1 < command.length && command[i + 1] !== '\n') i++
    } else if (c === '&' && (following === '>' || command[i - 1] === '>')) {
      // `&>file` and `2>&1`: output plumbing, not a separator.
      if (command[i - 1] === '>') {
        wantsRedirect = false
        i++
      }
    } else if (c === '>') {
      const isStdout = word === null || word === '1'
      if (word === '1' || word === '2') word = null
      endWord()
      if (following === '>') i++
      if (isStdout) wantsRedirect = true
      else {
        // `2>file`: skip the name.
        while (/[ \t]/.test(command[i + 1] ?? '')) i++
        while (i + 1 < command.length && !/[\s;|&]/.test(command[i + 1]!)) i++
        if (command[i + 1] === '&' && command[i] === '>') i += 2
      }
    } else if (c === '|' || c === ';' || c === '\n' || c === '&' || c === '(' || c === ')') {
      const isDouble = following === c
      endSegment(c === '|' && !isDouble)
      if (isDouble) i++
    } else if (/\s/.test(c)) {
      endWord()
    } else {
      word = (word ?? '') + c
    }
  }
  endSegment(false)

  return segments
}

const isUrl = (text: string) => /^(https?|ftp):\/\//i.test(text)

export const nameOf = (url: string): string => {
  const path = url.replace(/^[a-z]+:\/\//i, '').replace(/[?#].*$/, '').replace(/\/+$/, '')
  const cut = path.lastIndexOf('/')
  const last = cut < 0 ? path : path.slice(cut + 1)
  try {
    return decodeURIComponent(last)
  } catch {
    return last
  }
}

const baseOf = (path: string) => path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || path

const join = (dir: string, path: string, home: string): string => {
  if (path === '~' || path.startsWith('~/')) return home + path.slice(1)
  if (/^([A-Za-z]:)?[\\/]/.test(path)) return path
  const rest = path.replace(/^(\.\/)+/, '')

  return rest === '' || rest === '.' ? dir : `${dir.replace(/[\\/]+$/, '')}/${rest}`
}

// Tools that show their own progress, or none: followed through their output.
const TOOLS: ReadonlyArray<readonly [RegExp, string]> = [
  [/^(yt-dlp|youtube-dl|gdown|aria2c|axel)\s+\S/, 'media/file'],
  [/^(pip3?|python3? -m pip|uv pip) (install|download)\b/, 'Python packages'],
  [/^uv (sync|add|tool install|python install)\b/, 'Python packages'],
  [/^(npm|pnpm) (install|i|ci|add)\b/, 'npm packages'],
  [/^(yarn|bun)( (install|add|i))?( -.*)?$/, 'npm packages'],
  [/^(yarn|bun) (install|add|i)\b/, 'npm packages'],
  [/^(npx |pnpm exec |python3? -m )?playwright install\b/, 'Playwright browsers'],
  [/^(apt|apt-get) .*?\b(install|download|update|upgrade)\b/, 'apt packages'],
  [/^(brew|choco|winget|conda|mamba|dnf|yum) .*?\b(install|download|upgrade)\b/, 'packages'],
  [/^(docker|podman)( image| compose)? pull\b/, 'container image'],
  [/^git lfs pull\b/, 'Git LFS files'],
  [/^(huggingface-cli|hf) download\b/, 'Hugging Face files'],
  [/^ollama pull\b/, 'Ollama model'],
  [/^cargo (fetch|install)\b/, 'Rust crates'],
  [/^go (mod download|get|install)\b/, 'Go modules'],
  [/^gh (release|run) download\b/, 'GitHub files'],
  [/^aws s3 (cp|sync) s3:/, 'S3 files'],
  [/^(gsutil|gcloud storage)( -m)? (cp|rsync)( -r)? gs:/, 'Cloud Storage files'],
  [/^kaggle .*\bdownload\b/, 'Kaggle files'],
]

const UNPACKERS = /^(tar|gunzip|unzip|bsdtar|zstd|xz|bunzip2|sh|bash|zsh|gpg|dd)$/
const CURL_TAKES_VALUE = 'AbcCdDeEFhHKmPQrTtuUwxXyYz'
const CURL_LONG_VALUE =
  /^--(header|data.*|request|user|user-agent|referer|cookie|cookie-jar|form.*|max-time|connect-timeout|retry|retry-delay|retry-max-time|proxy|cacert|capath|cert|key|range|limit-rate|write-out|config|resolve|json|continue-at|url-query|speed-time|speed-limit)$/

const curl = (words: string[], segment: Segment, reader: string | undefined): Omit<Target, 'kind'>[] => {
  const urls: string[] = []
  const names: string[] = []
  let remoteNames = 0
  let isRemoteAll = false
  let dir: string | undefined

  for (let i = 0; i < words.length; i++) {
    const w = words[i]!
    if (isUrl(w)) urls.push(w)
    else if (w === '--output') names.push(words[++i] ?? '')
    else if (w.startsWith('--output=')) names.push(w.slice(9))
    else if (w === '--url') urls.push(words[++i] ?? '')
    else if (w === '--output-dir') dir = words[++i]
    else if (w === '--remote-name') remoteNames++
    else if (w === '--remote-name-all') isRemoteAll = true
    else if (w === '--upload-file' || w === '--head') return []
    else if (CURL_LONG_VALUE.test(w)) i++
    else if (/^-[^-]/.test(w)) {
      for (let j = 1; j < w.length; j++) {
        const flag = w[j]!
        if (flag === 'T' || flag === 'I') return []
        if (flag === 'O') remoteNames++
        else if (flag === 'o') {
          names.push(w.slice(j + 1) || (words[++i] ?? ''))
          break
        } else if (CURL_TAKES_VALUE.includes(flag)) {
          if (j === w.length - 1) i++
          break
        }
      }
    }
  }

  const inDir = (name: string) => (dir === undefined ? name : `${dir}/${name}`)

  return urls.flatMap((url, i) => {
    const named = names[i]
    if (named !== undefined) {
      return named === '-' ? [] : [{ label: baseOf(named), path: inDir(named), url }]
    }
    if (isRemoteAll || i < names.length + remoteNames) {
      return [{ label: nameOf(url), path: inDir(nameOf(url)), url }]
    }
    if (segment.redirect !== undefined) {
      return [{ label: baseOf(segment.redirect), path: segment.redirect, url }]
    }

    return reader !== undefined && UNPACKERS.test(reader) ? [{ label: nameOf(url), url }] : []
  })
}

const wget = (words: string[], segment: Segment): Omit<Target, 'kind'>[] => {
  const urls: string[] = []
  let name: string | undefined
  let dir: string | undefined

  for (let i = 0; i < words.length; i++) {
    const w = words[i]!
    const short = /^-[a-zA-Z]*?([OP])(.*)$/.exec(w)
    if (isUrl(w)) urls.push(w)
    else if (w === '--spider') return []
    else if (w === '--output-document') name = words[++i]
    else if (w === '--directory-prefix') dir = words[++i]
    else if (w.startsWith('--output-document=')) name = w.slice(18)
    else if (w.startsWith('--directory-prefix=')) dir = w.slice(19)
    else if (/^--(header|user-agent|referer|post-data|tries|timeout|user|password)$/.test(w)) i++
    else if (short && !w.startsWith('--')) {
      const value = short[2] || words[++i]
      if (short[1] === 'O') name = value
      else dir = value
    }
  }

  if (name === '-') name = segment.redirect ?? '-'

  return urls.map(url => {
    if (name === '-') return { label: nameOf(url), url }
    const file = name ?? (dir === undefined ? nameOf(url) : `${dir}/${nameOf(url)}`)

    return { label: baseOf(file), path: file, url }
  })
}

const powershell = (words: string[]): Omit<Target, 'kind'>[] => {
  const after = (flag: RegExp) => {
    const at = words.findIndex(w => flag.test(w))

    return at < 0 ? undefined : words[at + 1]
  }
  const url = after(/^-(uri|source)$/i) ?? words.find(isUrl)
  const path = after(/^-(outfile|destination)$/i)

  return url === undefined || path === undefined ? [] : [{ label: baseOf(path), path, url }]
}

/** The downloads a shell command would make; `[]` when it makes none we know. */
export const targetsOf = (command: string, cwd: string, home = ''): Target[] => {
  const segments = split(command)
  const variables = new Map<string, string>([['HOME', home], ['PWD', cwd]])
  const found: Target[] = []
  let dir = cwd

  const expand = (text: string) =>
    text.replace(/\$(?:\{(\w+)\}|(\w+))/g, (all, a, b) => variables.get(a ?? b) ?? all)

  segments.forEach((segment, at) => {
    let words = segment.words.map(expand)
    while (words[0] !== undefined && /^\w+=/.test(words[0])) {
      const [, key, value] = /^(\w+)=([\s\S]*)$/.exec(words[0])!
      if (words.length === 1 || key === undefined) variables.set(key!, value!)
      words = words.slice(1)
    }
    for (;;) {
      const first = words[0] ?? ''
      if (/^(sudo|time|nohup|command|exec|then|do|else|if|!|\{)$/.test(first)) words = words.slice(1)
      else if (first === 'timeout') words = words.slice(2)
      else break
      while (first === 'sudo' && words[0]?.startsWith('-')) words = words.slice(1)
    }

    const program = baseOf(words[0] ?? '').replace(/\.exe$/i, '')
    const rest = words.slice(1)
    const redirect = segment.redirect === undefined ? undefined : expand(segment.redirect)
    const here: Segment = { ...segment, ...(redirect !== undefined && { redirect }) }

    if (program === 'cd' || program === 'pushd') {
      if (rest[0] !== undefined) dir = join(dir, rest[0], home)

      return
    }

    let raw: Omit<Target, 'kind'>[] = []
    const reader = segment.isPiped
      ? segments[at + 1]?.words.find(w => w !== 'sudo')
      : undefined

    if (/^(invoke-webrequest|iwr|start-bitstransfer)$/i.test(program) || rest.some(w => /^-outfile$/i.test(w))) {
      raw = powershell(rest)
    } else if (program === 'curl') raw = curl(rest, here, reader)
    else if (program === 'wget') raw = wget(rest, here)
    else if (program === 'git' && rest.includes('clone')) {
      const names = rest.slice(rest.indexOf('clone') + 1)
      const at = names.findIndex(w => isUrl(w) || /^(git@|ssh:|git:)/.test(w))
      const repo = names[at]
      if (repo !== undefined) {
        const label = nameOf(repo).replace(/\.git$/, '')
        const into = names[at + 1]
        const folder = into === undefined || into.startsWith('-') ? label : into
        found.push({ label: `${label} (git clone)`, path: join(dir, folder, home), kind: 'git' })
      }

      return
    } else {
      const line = [program, ...rest].join(' ')
      const isHelp = /\s(--help|--version|--dry-run|-h|-F|--list-formats|--simulate)(\s|$)/.test(line)
      const tool = isHelp ? undefined : TOOLS.find(([pattern]) => pattern.test(line))
      if (tool !== undefined) {
        const link = rest.find(isUrl)
        const label = tool[1] === 'media/file'
          ? `${program}${link === undefined ? '' : `: ${nameOf(link)}`}`
          : `${tool[1]} (${program})`
        found.push({ label, kind: 'output' })
      }

      return
    }

    for (const one of raw) {
      const path = one.path === undefined || one.path.includes('$') ? undefined : join(dir, one.path, home)
      if (path !== undefined && /^\/dev\/|[\\/]?NUL$/i.test(path)) continue
      const url = one.url === undefined || /[$`{]/.test(one.url) ? undefined : one.url
      found.push({
        label: one.label.includes('$') ? 'file' : one.label || 'file',
        kind: path === undefined ? 'output' : 'file',
        ...(path !== undefined && { path }),
        ...(url !== undefined && { url }),
      })
    }
  })

  return found
}

export type Reading = {
  fraction?: number
  received?: number
  total?: number
  speed?: number
}

const SCALE: Record<string, number> = { '': 0, k: 1, m: 2, g: 3, t: 4, p: 5 }

/** `12.3MiB`, `4M`, `800kB` or `512` in bytes. */
export const bytesOf = (amount: string, unit = ''): number => {
  const base = /^[a-z]b$/i.test(unit) ? 1000 : 1024
  const letter = unit.toLowerCase().replace(/i?b$/, '')

  return Math.round(Number(amount) * base ** (SCALE[letter] ?? 0))
}

const sized = (text: string): number => {
  const match = /^([\d.]+)([a-z]*)$/i.exec(text)

  return match ? bytesOf(match[1]!, match[2]) : 0
}

const UNIT = '([KMGT]i?B?|B)'
const CURL =
  /^\s*(\d{1,3})\s+([\d.]+[kMGTP]?)\s+\d{1,3}\s+([\d.]+[kMGTP]?)\s+\d{1,3}\s+[\d.]+[kMGTP]?\s+([\d.]+[kMGTP]?)\s+[\d.]+[kMGTP]?\s+\S+\s+\S+\s+\S+\s+([\d.]+[kMGTP]?)\s*$/

const readLine = (line: string): Reading | undefined => {
  const meter = CURL.exec(line)
  if (meter) {
    const total = sized(meter[2]!)
    const received = sized(meter[3]!)

    return {
      received,
      speed: sized(meter[5]!),
      ...(total > 0 && { total, fraction: Math.min(1, received / total) }),
    }
  }

  const dots = /^\s*(\d+)K[ .,]+(\d{1,3})%\s+([\d.]+)([KMG]?)/.exec(line)
  if (dots) {
    const fraction = Number(dots[2]) / 100

    return { fraction, received: Number(dots[1]) * 1024, speed: bytesOf(dots[3]!, dots[4]) }
  }

  const reading: Reading = {}
  const percent = /(\d{1,3}(?:\.\d+)?)\s?%/.exec(line)
  const speed = new RegExp(`([\\d.]+)\\s?${UNIT}/s`, 'i').exec(line)
    ?? new RegExp(`\\bDL:([\\d.]+)${UNIT}`).exec(line)
  const pair = new RegExp(`([\\d.]+)\\s?${UNIT}?\\s?/\\s?([\\d.]+)\\s?${UNIT}(?!/s)`, 'i').exec(line)
  const of = new RegExp(`%\\s+of\\s+~?\\s*([\\d.]+)\\s?${UNIT}`, 'i').exec(line)
  const git = new RegExp(`,\\s*([\\d.]+)\\s${UNIT}\\s\\|`).exec(line)

  if (percent && Number(percent[1]) <= 100) reading.fraction = Number(percent[1]) / 100
  if (speed) reading.speed = bytesOf(speed[1]!, speed[2])
  if (pair) {
    reading.received = bytesOf(pair[1]!, pair[2] ?? pair[4])
    reading.total = bytesOf(pair[3]!, pair[4])
    if (reading.total > 0) reading.fraction ??= Math.min(1, reading.received / reading.total)
  } else if (of) {
    reading.total = bytesOf(of[1]!, of[2])
    if (reading.fraction !== undefined) reading.received = Math.round(reading.total * reading.fraction)
  } else if (git) reading.received = bytesOf(git[1]!, git[2])

  return reading.fraction === undefined && reading.speed === undefined ? undefined : reading
}

/** The newest progress in the end of a command's output. */
export const readOutput = (text: string): Reading | undefined => {
  const lines = text.split(/[\r\n]+/).filter(line => line.trim() !== '')

  for (const line of lines.slice(-12).reverse()) {
    const reading = readLine(line)
    if (reading) return reading
  }

  const layers = lines.filter(line => /: Pulling fs layer/.test(line)).length
  const ready = lines.filter(line => /: Pull complete/.test(line)).length

  return layers > 0 ? { fraction: Math.min(1, ready / layers) } : undefined
}

export const formatBytes = (bytes: number): string => {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let at = 0
  while (value >= 1000 && at < units.length - 1) {
    value /= 1000
    at++
  }

  return `${at === 0 || value >= 100 ? Math.round(value) : value.toFixed(1)} ${units[at]}`
}

export const formatTime = (seconds: number): string => {
  const s = Math.max(0, Math.round(seconds))
  if (s < 60) return `${s}s`
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`

  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`
}

export const sparkline = (samples: readonly number[]): string => {
  const peak = Math.max(...samples, 1)

  return samples.map(one => '▁▂▃▄▅▆▇█'[Math.min(7, Math.floor((one / peak) * 7.99))]).join('')
}
