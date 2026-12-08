export function networkRecoveryCountdown(resumesAt: string | null, now: number): string {
  if (!resumesAt) return '—'
  const reset = new Date(resumesAt)
  if (!Number.isFinite(reset.getTime())) return '—'
  const current = new Date(now)
  const days = Math.round((Date.UTC(reset.getFullYear(), reset.getMonth(), reset.getDate()) - Date.UTC(current.getFullYear(), current.getMonth(), current.getDate())) / 86_400_000)
  return days > 0 ? `${days}d` : `${Math.max(0, Math.ceil((reset.getTime() - now) / 3_600_000))}h`
}
