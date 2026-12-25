import { describe, expect, it } from 'vitest'
import zh from '@/i18n/locales/zh/common'
import en from '@/i18n/locales/en/common'
import { buildAuthErrorMessage, isCreateAccountRecoveryError } from '@/utils/authError'

function translator(locale: typeof zh | typeof en) {
  return (key: string) => {
    const labels: Record<string, unknown> = key.startsWith('auth.errors.') ? locale.auth.errors : locale.auth
    return String(labels[key.split('.').pop()!] ?? key)
  }
}

const t = translator(zh)

describe('buildAuthErrorMessage', () => {
  it.each([
    [401, 'INVALID_CREDENTIALS', '邮箱或密码错误'],
    [403, 'USER_NOT_ACTIVE', '账号已被禁用'],
    [409, 'EMAIL_EXISTS', '该邮箱已注册'],
    [400, 'INVALID_VERIFY_CODE', '邮箱验证码错误或已过期'],
    [400, 'IMAGE_CAPTCHA_INVALID', '输入新图中的字符'],
    [400, 'TOTP_INVALID_CODE', '动态验证码错误'],
    [429, 'VERIFY_CODE_MAX_ATTEMPTS', '重新获取验证码'],
    [429, undefined, '操作过于频繁'],
    [503, 'INTERNAL_ERROR', '服务暂时不可用'],
    [0, 'ERR_NETWORK', '网络连接失败'],
  ] as const)('translates %i %s in both API error shapes', (status, reason, expected) => {
    const data = { code: status, reason, message: 'Request failed with status code ' + status }
    expect(buildAuthErrorMessage({ ...data, status }, t, 'fallback')).toContain(expected)
    expect(buildAuthErrorMessage({ response: { data, status } }, t, 'fallback')).toContain(expected)
  })

  it('uses English when selected and never displays server diagnostics or transport codes', () => {
    expect(buildAuthErrorMessage({ reason: 'EMAIL_EXISTS' }, translator(en), 'fallback')).toContain('already registered')
    for (const message of ['Request failed with status code 401', 'Invalid request: Key: email', 'UNKNOWN_ERROR']) {
      expect(buildAuthErrorMessage({ message }, t, '请重试')).toBe('请重试')
    }
    expect(buildAuthErrorMessage({ status: 500, message: 'private details' }, t, 'fallback')).toBe(zh.auth.errors.SERVICE_UNAVAILABLE)
  })

  it('only switches to account linking on an explicit business reason', () => {
    expect(isCreateAccountRecoveryError({ status: 409, code: 409, reason: 'EMAIL_EXISTS' })).toBe(true)
    expect(isCreateAccountRecoveryError({ response: { data: { code: 409, step: 'bind_login' } } })).toBe(true)
    expect(isCreateAccountRecoveryError({ code: 409, error: { type: 'upstream_error' } })).toBe(false)
  })

  it('prefers response detail message when available', () => {
    const message = buildAuthErrorMessage(
      {
        response: {
          data: {
            detail: 'detailed message',
            message: 'plain message'
          }
        },
      },
      t, 'fallback'
    )
    expect(message).toBe('detailed message')
  })

  it('falls back to response message when detail is unavailable', () => {
    const message = buildAuthErrorMessage(
      {
        response: {
          data: {
            message: 'plain message'
          }
        },
      },
      t, 'fallback'
    )
    expect(message).toBe('plain message')
  })

  it('falls back to error.message when response payload is unavailable', () => {
    const message = buildAuthErrorMessage(
      {
        message: 'error message'
      },
      t, 'fallback'
    )
    expect(message).toBe('error message')
  })

  it('uses fallback when no message can be extracted', () => {
    expect(buildAuthErrorMessage({}, t, 'fallback')).toBe('fallback')
  })
})
