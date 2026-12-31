import { apiClient } from '@/api/client'

// The server arbitrates concurrent tabs and devices. Skip future requests on
// this browser once the server has acknowledged the account.
export async function claimRecapPrompt(id: number): Promise<boolean> {
  const key = 'recap-2026-seen-' + id
  try {
    if (localStorage.getItem(key)) return false
    const { data } = await apiClient.post<{ show: boolean }>('/usage/recap/2026/prompt')
    localStorage.setItem(key, '1')
    return data.show && !localStorage.getItem('recap-2026-dismissed-' + id)
  } catch {
    // A failed reminder should never block the console or the report.
    return false
  }
}
