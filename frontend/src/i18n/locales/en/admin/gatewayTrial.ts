export default {
  gatewayTrial: {
    title: 'Gateway management', description: 'Route new text and model list requests. Existing requests stay on their original instance.',
    mode: 'Current policy', builtin: 'Built-in gateway', standalone: 'Standalone gateway', users: 'Selected users', canary: 'Percentage of users',
    ready: 'Standalone gateway online', offline: 'Standalone gateway unavailable', active: 'In progress', total: 'Received since startup',
    restricted: 'The trial is limited to user 2. All other users stay on the built-in gateway.', scope: 'Media, WebSocket and other routes stay on the built-in gateway.',
    expired: 'Gateway restarted or missed heartbeats. Traffic returned to the built-in gateway.', local_errors: 'Repeated local errors triggered automatic rollback.',
    billing_conflict: 'Billing request conflict triggered automatic rollback. Check the charges.',
    rollback: 'Switch back immediately', apply: 'Apply routing policy', saved: 'Routing policy updated', failed: 'Unable to read or update gateway status',
    ids: 'User IDs (comma separated)', percent: 'Percentage of users (1–99%)', confirm: 'Route new requests in this scope to the standalone gateway?',
    route: 'Enable the trial on the frontend proxy and check the received count to verify traffic.', refresh: 'Refresh'
  }
}
