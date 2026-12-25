import { extractApiErrorCode } from './apiError'

interface AuthError {
  status?: number
  reason?: string
  code?: string | number
  message?: string
  detail?: string
  error?: unknown
  step?: string
  intent?: string
  response?: { status?: number; data?: AuthError }
}

const bindLoginReasons = new Set([
  'email_exists', 'bind_login_required', 'bind_login', 'adopt_existing_user_by_email',
  'existing_account_required', 'existing_account_binding_required',
])

export function isCreateAccountRecoveryError(error: unknown): boolean {
  const err = error as AuthError | undefined
  const data = err?.response?.data ?? err
  if (!data) return false
  return [data.reason, data.error, data.code, data.step, data.intent].some(
    value => typeof value === 'string' && bindLoginReasons.has(value.trim().toLowerCase())
  )
}

// Reuse the same wording as the corresponding form validation.
const formMessages: Record<string, string> = {
  EMAIL_DOMAIN_REGISTRATION_LIMIT: 'emailDomainRegistrationLimit',
  EMAIL_SUFFIX_NOT_ALLOWED: 'emailSuffixNotAllowed',
  INVALID_EMAIL: 'invalidEmail',
  EMAIL_VERIFY_REQUIRED: 'codeRequired',
  VERIFY_CODE_REQUIRED: 'codeRequired',
  IMAGE_CAPTCHA_INVALID: 'imageCaptchaInvalid',
  INVITATION_CODE_REQUIRED: 'invitationCodeRequired',
  OAUTH_INVITATION_REQUIRED: 'invitationCodeRequired',
  INVITATION_CODE_INVALID: 'invitationCodeInvalid',
  PASSKEY_VERIFICATION_FAILED: 'passkeyFailed',
  PENDING_AUTH_SESSION_INVALID: 'reloginRequired',
  PENDING_AUTH_SESSION_EXPIRED: 'reloginRequired',
  INVALID_RESET_TOKEN: 'invalidOrExpiredToken',
  TURNSTILE_VERIFICATION_FAILED: 'turnstileFailed',
  ALIYUN_CAPTCHA_VERIFICATION_FAILED: 'turnstileFailed',
  TENCENT_CAPTCHA_VERIFICATION_FAILED: 'turnstileFailed',
}

export function buildAuthErrorMessage(error: unknown, t: (key: string) => string, fallback: string): string {
  if (!error || typeof error !== 'object') return fallback
  const err = error as AuthError
  const data = err.response?.data ?? err
  const status = err.response?.status ?? err.status ?? (typeof data.code === 'number' ? data.code : undefined)
  if (status === 0) return t('auth.errors.NETWORK_ERROR')
  if (status && status >= 500) return t('auth.errors.SERVICE_UNAVAILABLE')

  const reason = extractApiErrorCode(error)
  if (reason && /^[A-Z][A-Z0-9_]+$/.test(reason)) {
    const key = formMessages[reason] ? 'auth.' + formMessages[reason] : 'auth.errors.' + reason
    const translated = t(key)
    if (translated !== key) return translated
  }
  if (status === 429) return t('auth.errors.RATE_LIMITED')
  if (status === 403) return t('auth.errors.ACCESS_DENIED')
  if (error instanceof DOMException) return fallback

  const message = data.detail || data.message || err.message
  if (typeof message !== 'string' || !message) return fallback
  const technical = /^(Request failed with status code|Invalid request:|error: code=|Unknown error$|[A-Z0-9_]+$)/
  return technical.test(message) ? fallback : message
}
