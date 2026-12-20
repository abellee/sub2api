export default {
  gatewayTrial: {
    title: 'Gateway management', description: 'Route new text and model list requests. Existing requests stay on their original instance.',
    mode: 'Current gateway mode', mixed: 'Built-in + standalone', configure: 'Change routing policy',
    reason: 'Rollback reason', manual: 'Manually switched to the built-in gateway.', trigger: 'Request that triggered rollback',
    requestID: 'Request ID', clientID: 'Client request ID', code: 'Error code', raw: 'Original error',
    response: 'Error returned to the client', truncated: 'Truncated', empty: 'No error body was returned', privacy: 'Credentials are masked. Restarting the trial clears this record.',
    builtin: 'Built-in gateway', standalone: 'Standalone gateway', users: 'Selected users', canary: 'Percentage of users',
    ready: 'Standalone gateway online', offline: 'Standalone gateway unavailable', active: 'In progress', total: 'Received since startup',
    restricted: 'The trial is limited to user 2. All other users stay on the built-in gateway.', scope: 'Media, WebSocket and other routes stay on the built-in gateway.',
    health_failed: 'Health checks failed until the gateway heartbeat expired. Traffic returned to the built-in gateway.',
    expired: 'Gateway restarted or missed heartbeats. Traffic returned to the built-in gateway.', local_errors: 'Five consecutive local 5xx errors triggered automatic rollback.',
    billing_conflict: 'Billing request conflict triggered automatic rollback. Check the charges.',
    rollback: 'Switch back immediately', apply: 'Apply routing policy', saved: 'Routing policy updated', failed: 'Unable to read or update gateway status',
    ids: 'User IDs (comma separated)', percent: 'Percentage of users (1–99%)', confirm: 'Route new requests in this scope to the standalone gateway?',
    route: 'Enable the trial on the frontend proxy and check the received count to verify traffic.', refresh: 'Refresh'
  }
}
