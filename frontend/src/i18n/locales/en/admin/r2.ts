export default {
  r2: {
    title: 'R2 Buckets', description: 'View Cloudflare R2 storage usage by account.',
    add: 'Add account', edit: 'Update account', remove: 'Remove account',
    empty: 'No connected R2 accounts', hint: 'Use Add account to load buckets and storage usage.',
    name: 'Account label (optional)', idHint: '32-character Cloudflare account ID',
    permissions: 'Use a Cloudflare API Token with Workers R2 Storage Read and Account Analytics Read permissions for this account. S3 keys cannot be used here.',
    verify: 'Verify and save', verifying: 'Verifying…', duplicate: 'Account already added. Update its token from the account panel.',
    confirmRemove: 'Remove the connection for {name}? All buckets and files will remain on Cloudflare.',
    count: 'Buckets · {count}', total: 'Capacity', used: 'Used', unlimited: 'Unlimited',
    partial: 'Some metrics are missing. Total usage and shares are unavailable.', noData: 'No data', noBuckets: 'No buckets in this account',
    legend: 'Each ring shows the bucket’s share of account usage. Select a bucket for details.',
    region: 'Location', jurisdiction: 'Jurisdiction', storage: 'Default storage class', created: 'Created',
    measured: 'Measured at', objects: 'Objects', uploads: 'Incomplete multipart uploads', payload: 'Payload', metadata: 'Metadata',
    failed: 'Unable to load or save. Please try again.',
    R2_ACCESS: 'Check the account ID, API token and R2 read permissions.', R2_ANALYTICS: 'Cannot read usage. Check Account Analytics read access.',
    R2_KEY: 'Configure a fixed TOTP_ENCRYPTION_KEY on the server first.', R2_DECRYPT: 'Cannot decrypt the token. Update the account.',
    R2_LIMIT: 'Cloudflare rate limit reached. Refresh later.', R2_API: 'Cannot read Cloudflare data. Refresh later.',
    R2_MISSING: 'Account removed. Reload this page.', R2_INPUT: 'Enter a valid account ID and API token.'
  }
}
