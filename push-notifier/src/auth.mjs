import crypto from 'node:crypto'
import http from 'node:http'
import https from 'node:https'
import { json } from 'node:stream/consumers'

function constantTimeEqual(left, right) {
  const a = Buffer.from(left)
  const b = Buffer.from(right)
  return a.length === b.length && crypto.timingSafeEqual(a, b)
}

function bearerToken(request) {
  const header = String(request.headers.authorization || '')
  return header.startsWith('Bearer ') ? header.slice(7).trim() : ''
}

export class AuthServiceUnavailable extends Error {}

async function currentUser(url, token) {
  // Node fetch adds Sec-Fetch-Mode: cors. The local /auth/me route treats
  // that as a browser visit and records a new affiliate device on every poll.
  try {
    const client = new URL(url).protocol === 'https:' ? https : http
    const response = await new Promise((resolve, reject) => {
      client.get(url, {
        headers: { Authorization: `Bearer ${token}`, Accept: 'application/json' },
        signal: AbortSignal.timeout(5000),
      }, resolve).on('error', reject)
    })
    if (response.statusCode !== 200) {
      response.resume()
      if (response.statusCode === 401 || response.statusCode === 403) return null
      throw new AuthServiceUnavailable(`auth HTTP ${response.statusCode}`)
    }
    const payload = await json(response)
    if (payload?.code !== undefined && payload.code !== 0) return null
    const user = payload?.data ?? payload
    if (!user || typeof user !== 'object' || Array.isArray(user)) throw new AuthServiceUnavailable('invalid auth response')
    return user
  } catch (error) {
    if (error instanceof AuthServiceUnavailable) throw error
    throw new AuthServiceUnavailable(error.name === 'AbortError' ? 'auth timeout' : 'auth lookup failed')
  }
}

export function createAdminAuthorizer({ devAdminToken, sub2apiAuthURL }) {
  return async function authorizeAdmin(request) {
    const token = bearerToken(request)
    if (!token) return false
    if (devAdminToken && constantTimeEqual(token, devAdminToken)) return true
    const user = await currentUser(sub2apiAuthURL, token)
    return user?.role === 'admin'
  }
}

export function createSubscriberUserResolver({ sub2apiAuthURL }) {
  return async function resolveSubscriberUser(request) {
    const token = bearerToken(request)
    if (!token) return null
    const user = await currentUser(sub2apiAuthURL, token)
    const id = Number(user?.id)
    const username = String(user?.username || '').trim()
    const email = String(user?.email || '').trim()
    if (!Number.isSafeInteger(id) || id <= 0 || (!username && !email)) return null
    return { id, username, email }
  }
}
