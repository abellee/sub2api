export default {
  gatewayTrial: {
    title: 'Gateway management', description: 'Route new text and model list requests. Existing requests stay on their original instance.',
    version: 'Version', versionMissing: 'The standalone gateway did not report its version. Check the deployed image.',
    versionMismatch: 'Gateway versions or commits differ. Check whether the standalone gateway is up to date.',
    mode: 'Current gateway mode', mixed: 'Built-in + standalone', configure: 'Change routing policy',
    reason: 'Rollback reason', manual: 'Manually switched to the built-in gateway.', trigger: 'Related error',
    requestID: 'Request ID', clientID: 'Client request ID', code: 'Error code', raw: 'Original error',
    response: 'Error returned to the client', truncated: 'Truncated', empty: 'No error body was returned', privacy: 'Credentials are masked. Restarting the trial clears this record.',
    builtin: 'Built-in gateway', standalone: 'Standalone gateway', users: 'Selected users', canary: 'Percentage of users',
    wave: 'Roll out in waves', startWave: 'Start rollout', waveActive: 'Wave policy active', target: 'Target share of users on standalone',
    wavePlan: 'Advance every {minutes} minutes through {steps} and hold at the final level.', nextWave: 'Next wave', waveComplete: 'All waves complete. Holding at 100%.',
    waveHint: 'Starts at the first step and continues after you close this page. Switching back or changing policies ends the rollout.',
    switchAll: 'Switch all to standalone', trial: 'Run trial for user 2', all: 'All eligible requests',
    ready: 'Standalone gateway online', offline: 'Standalone gateway unavailable', traffic: 'Actual traffic', active: 'In progress', last_minute: 'Received in 60s', total: 'Received since startup',
    share: 'Standalone share of requests (last 60s)', refreshHint: 'Updates every 5 seconds. Counts all eligible requests, including failures. A dash means no traffic or missing data.',
    canaryHint: 'Each user stays on the same gateway. Request share can differ from user share because activity varies.',
    restricted: 'Only user 2 can use this deployment. Enable GATEWAY_TRIAL_ALLOW_PUBLIC and recreate the standalone gateway to unlock other policies.',
    scope: 'Only text and model list requests are eligible. Media, WebSocket and other routes stay on the built-in gateway.',
    manualOnly: 'Automatic rollback is paused. Switch back manually if the gateway fails.', warning: 'Standalone gateway alert',
    health_failed: 'Health checks failed until the gateway heartbeat expired.',
    expired: 'Gateway restarted or missed heartbeats.', local_errors: 'Five consecutive local 5xx errors.',
    scope_changed: 'The current deployment cannot serve the selected policy. Matching requests will fail. Change the policy or switch back manually.',
    billing_conflict: 'Billing request conflict. Check the charges.',
    rollback: 'Switch back immediately', apply: 'Apply routing policy', saved: 'Routing policy updated', failed: 'Unable to read or update gateway status',
    ids: 'User IDs (comma separated)', percent: 'Percentage of users (1–99%)', confirm: 'Route new requests in this scope to the standalone gateway?',
    refresh: 'Refresh'
  }
}
