import { apiClient, buildApiUrl } from '@/api/client'
import { ADMIN_UI_REQUEST_HEADER } from '@/api/adminUIRequest'

export async function supportsAccountInflation(direct = false): Promise<boolean> {
  try {
    const { data } = await apiClient.get<{ version: number; direct_probe?: boolean }>('/admin/accounts/inflation-capabilities')
    return data.version === 1 && (!direct || data.direct_probe === true)
  } catch { return false }
}

export interface InflationMeasurement {
  token_count: number
  output_tokens: number | null
  output_field?: string
  reasoning_tokens: number | null
  reasoning_text_tokens?: number
  reasoning_redacted?: boolean
  encoding: string
  error?: string
}

export interface InflationEvent {
  type: string
  text?: string
  model?: string
  error?: string
  success?: boolean
  data?: InflationMeasurement
}

export function inflationRate(measurement: InflationMeasurement): number | null {
  if (measurement.error || measurement.token_count <= 0 || measurement.output_tokens === null) return null
  const reasoning = measurement.reasoning_tokens ?? 0
  if (reasoning < 0 || reasoning > measurement.output_tokens || measurement.output_tokens < 0) return null
  return ((measurement.output_tokens - reasoning) / measurement.token_count - 1) * 100
}

export interface InflationProbeOptions {
  model: string
  prompt: string
  encoding: string
  timeoutSeconds?: number
}

export interface DirectInflationTarget {
  base_url: string
  api_key: string
  protocol: 'anthropic' | 'chat_completions' | 'responses'
}

export async function probeDirectInflation(
  target: DirectInflationTarget,
  options: InflationProbeOptions,
  onEvent: (event: InflationEvent) => void,
  signal: AbortSignal
): Promise<void> {
  return streamInflation('/admin/accounts/inflation-probe', {
    ...target,
    model_id: options.model,
    prompt: options.prompt,
    tokenizer_encoding: options.encoding,
    timeout_seconds: options.timeoutSeconds ?? 120
  }, onEvent, signal)
}

export async function probeAccountInflation(
  id: number,
  options: InflationProbeOptions,
  onEvent: (event: InflationEvent) => void,
  signal: AbortSignal
): Promise<void> {
  return streamInflation(`/admin/accounts/${id}/test`, {
    model_id: options.model,
    prompt: options.prompt,
    mode: 'text',
    measure_tokens: true,
    tokenizer_encoding: options.encoding,
    timeout_seconds: options.timeoutSeconds ?? 120
  }, onEvent, signal)
}

async function streamInflation(
  path: string,
  body: Record<string, unknown>,
  onEvent: (event: InflationEvent) => void,
  signal: AbortSignal
): Promise<void> {
  const response = await fetch(buildApiUrl(path), {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${localStorage.getItem('auth_token') || ''}`,
      'Content-Type': 'application/json',
      [ADMIN_UI_REQUEST_HEADER]: '1'
    },
    body: JSON.stringify(body),
    signal
  })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  if (!response.headers.get('content-type')?.includes('text/event-stream')) {
    throw new Error('Expected an SSE response')
  }
  const reader = response.body?.getReader()
  if (!reader) throw new Error('Empty response body')
  const decoder = new TextDecoder()
  let buffer = ''
  let dataLines: string[] = []
  const dispatch = () => {
    if (dataLines.length) onEvent(JSON.parse(dataLines.join('\n')) as InflationEvent)
    dataLines = []
  }
  const line = (value: string) => {
    value = value.replace(/\r$/, '')
    if (!value) dispatch()
    else if (value.startsWith('data:')) dataLines.push(value.slice(5).replace(/^ /, ''))
  }
  try {
    while (true) {
      const { value, done } = await reader.read()
      buffer += done ? decoder.decode() : decoder.decode(value, { stream: true })
      let end: number
      while ((end = buffer.indexOf('\n')) >= 0) {
        line(buffer.slice(0, end))
        buffer = buffer.slice(end + 1)
      }
      if (done) break
    }
    if (buffer) line(buffer)
    dispatch()
  } finally {
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
