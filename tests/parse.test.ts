import { expect, test } from 'claude-code/testing'

import { bytesOf, readOutput, targetsOf } from '../hooks/parse'

const files = (command: string) => targetsOf(command, '/w', '/home/me').map(t => t.path ?? t.label)

test('finds where a command saves', async () => {
  expect(files('curl -fsSLo out.zip https://a.b/x.zip')).toEqual(['/w/out.zip'])
  expect(files('curl -LO "https://a.b/x%20y.zip?sig=1"')).toEqual(['/w/x y.zip'])
  expect(files('curl -H "A: b" https://a.b/x.bin > ~/x.bin 2>&1')).toEqual(['/home/me/x.bin'])
  expect(files('D=/tmp/d; mkdir -p $D && cd $D && curl -O https://a.b/1.iso & wget -q https://a.b/2.iso -P sub')).toEqual(['/tmp/d/1.iso', '/tmp/d/sub/2.iso'])
  expect(files('curl -sL https://a.b/n.tar.gz | sudo tar xz')).toEqual(['n.tar.gz'])
  expect(files('git clone --depth 1 https://github.com/a/repo.git')).toEqual(['/w/repo'])
  expect(files('sudo apt-get install -y ffmpeg 2>/dev/null')).toEqual(['apt packages (apt-get)'])
  expect(files('Invoke-WebRequest -Uri https://a.b/s.exe -OutFile C:\\t\\s.exe')).toEqual(['C:\\t\\s.exe'])
  expect(files('curl -sS https://a.b/m -o /w/m 2>err.log && echo ok')).toEqual(['/w/m'])
})

test('leaves other commands alone', async () => {
  for (const command of [
    'curl -s https://api.a.b/v1/me', 'curl -o /dev/null https://a.b', 'curl -I https://a.b/x.zip',
    'curl -T f https://a.b/f', 'echo "curl -O https://a.b/x"', 'ls -la # wget https://a.b/x',
    'yarn build', 'bun test', 'pip --version', 'wget --spider https://a.b/x', 'cat > out.txt',
  ]) {
    expect(files(command)).toEqual([])
  }
})

test('reads progress as each tool prints it', async () => {
  const at = (text: string) => readOutput(text)
  expect(at('  0 100M\r 45 4076k   45 1850k    0     0  2310k      0  0:00:01 --:--:--  0:00:01 2309k')?.received).toBe(1850 * 1024)
  expect(at('  3200K .......... .......... 12% 3.41M 8s')?.fraction).toBe(0.12)
  expect(at('[download]  50.0% of   10.00MiB at    2.00MiB/s ETA 00:03')).toEqual({ fraction: 0.5, received: 5 * 1024 ** 2, total: 10 * 1024 ** 2, speed: 2 * 1024 ** 2 })
  expect(at('model.bin:  44%|████▌     | 1.2G/2.7G [00:10<00:12, 120MB/s]')?.speed).toBe(120e6)
  expect(at('[#2089b0 400.0KiB/33.2MiB(1%) CN:1 DL:115.7KiB ETA:4m51s]')?.fraction).toBe(0.01)
  expect(at('Receiving objects:  45% (450/1000), 12.0 MiB | 4.5 MiB/s')?.received).toBe(12 * 1024 ** 2)
  expect(at('a: Pulling fs layer\nb: Pulling fs layer\na: Pull complete')?.fraction).toBe(0.5)
  expect(at('all good')).toBe(undefined)
  expect(bytesOf('1.5', 'GB')).toBe(1.5e9)
})
