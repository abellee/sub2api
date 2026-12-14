import { shallowRef } from 'vue'
import { apiClient } from './client'

interface PendingMail {
  email?: string
  send: (proof: string) => Promise<boolean>
  cancel: () => void
}

export const pendingMail = shallowRef<PendingMail | null>(null)

export async function loadMailCaptcha(signal: AbortSignal) {
  const { data } = await apiClient.get<{ id: string; image: string }>('/auth/image-captcha', { signal })
  return data
}

// Only a cancelled dialog returns null. A wrong answer keeps the original request pending.
export function postMail<T>(url: string, body?: { email: string }): Promise<T | null> {
  if (pendingMail.value) return Promise.resolve(null)
  return new Promise((resolve, reject) => {
    pendingMail.value = {
      email: body?.email,
      cancel() {
        pendingMail.value = null
        resolve(null)
      },
      async send(proof) {
        try {
          const { data } = await apiClient.post<T>(url, body, { headers: { 'X-Image-Captcha': proof } })
          resolve(data)
        } catch (err) {
          if ((err as { reason?: string })?.reason === 'IMAGE_CAPTCHA_INVALID') return false
          reject(err)
        }
        pendingMail.value = null
        return true
      }
    }
  })
}
