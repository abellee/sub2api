import assert from 'node:assert/strict'
import http from 'node:http'
import test from 'node:test'
import { createAdminAuthorizer, createSubscriberUserResolver } from '../src/auth.mjs'
import { createServer } from '../src/server.mjs'

async function listen(t, server) {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  t.after(() => new Promise(resolve => {
    server.close(resolve)
    server.closeAllConnections()
  }))
  return `http://127.0.0.1:${server.address().port}`
}

async function fixture(t, handler) {
  const origin = await listen(t, http.createServer(handler))
  const config = { sub2apiAuthURL: origin + '/api/v1/auth/me', devAdminToken: 'local-token' }
  const baseURL = await listen(t, createServer({
    store: { state: { groupJobs: [] }, overview: () => ({}), listPageNotices: (_, __, id) => [id] },
    authorizeAdmin: createAdminAuthorizer(config),
    resolveSubscriberUser: createSubscriberUserResolver(config),
    logger: { error() {} },
  }))
  return (token, path = '/admin/overview') => fetch(baseURL + '/push-api/v1' + path, {
    headers: {
      ...(token && { Authorization: `Bearer ${token}` }),
      Cookie: 'session=browser', Origin: 'https://example.test', 'X-Affiliate-Fingerprint': 'browser',
    },
  })
}

test('admin and subscriber lookups send only service headers and check the current role each time', async t => {
  const calls = []
  let role = 'admin'
  const get = await fixture(t, (req, res) => {
    calls.push(req)
    res.end(JSON.stringify({ code: 0, data: { id: 2, username: 'viewer', role } }))
  })
  assert.equal((await get('local-token')).status, 200)
  assert.equal((await get('')).status, 403)
  assert.equal(calls.length, 0)
  assert.equal((await get('real-token')).status, 200)
  role = 'user'
  assert.equal((await get('real-token')).status, 403)
  const page = await get('real-token', '/page-notifications')
  assert.deepEqual((await page.json()).notices, [2])
  assert.equal(calls.length, 3)
  for (const { method, url, headers } of calls) {
    assert.equal(method, 'GET')
    assert.equal(url, '/api/v1/auth/me')
    assert.equal(headers.authorization, 'Bearer real-token')
    for (const key of ['sec-fetch-mode', 'cookie', 'origin', 'x-affiliate-fingerprint', 'x-forwarded-for']) {
      assert.equal(headers[key], undefined, key)
    }
  }
})

test('explicit denials stay separate from auth outages and malformed responses', async t => {
  const get = await fixture(t, (req, res) => {
    const status = Number(req.headers.authorization.split(' ')[1])
    res.writeHead(status)
    res.end('private upstream error')
  })
  for (const status of [401, 403]) {
    assert.equal((await get(status)).status, 403)
    assert.equal((await get(status, '/page-notifications')).status, 401)
  }
  for (const status of [500, 429, 200]) {
    for (const path of ['/admin/overview', '/page-notifications']) {
      const response = await get(status, path)
      assert.equal(response.status, 503)
      assert.doesNotMatch(await response.text(), /private upstream error/)
    }
  }
})

test('auth timeouts, including a stalled response body, return 503', { timeout: 12000 }, async t => {
  const get = await fixture(t, (req, res) => {
    if (req.headers.authorization === 'Bearer body') res.write('{"data":')
  })
  const responses = await Promise.all([get('headers'), get('body', '/page-notifications')])
  assert.deepEqual(responses.map(r => r.status), [503, 503])
})
