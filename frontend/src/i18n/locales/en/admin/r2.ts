export default {
  r2: {
    title: 'R2 Buckets', description: 'View Cloudflare R2 storage usage by account.',
    add: 'Add account', edit: 'Update account', remove: 'Remove account',
    empty: 'No connected R2 accounts', hint: 'Use Add account to load buckets and storage usage.',
    name: 'Account label (optional)', idHint: '32-character Cloudflare account ID',
    permissions: 'The API token needs R2 and Account Analytics read access. Use the S3 access key ID and secret with object read and write permissions for App Key and Secret App Key.',
    interval: 'Refresh every {minutes} min', minutes: 'Refresh interval (1–1440 minutes)', checked: 'Last refresh', free: 'Account available',
    keep: 'Leave stored credentials blank to keep them.', endpointHint: 'Optional public HTTPS address. Use {bucket} for the bucket name. Leave blank for one-hour links.',
    details: 'Details', upload: 'Upload', start: 'Start upload', link: 'Access link', privateLink: 'Access link (valid for one hour)', copy: 'Copy link', copied: 'Copied', copyManually: 'Copy this link manually.',
    setup: 'Update the account with S3 credentials first.', direct: 'Uploads go directly to this bucket. Allow PUT from this site in the bucket CORS settings.',
    R2_SPACE: 'Select a nonempty file within the available space. Complete usage data is required.', R2_TRANSFER: 'Upload failed. Check S3 and bucket CORS permissions.',
    R2_BUSY: 'Wait for pending uploads and temporary assets to expire before removal.', R2_CONFIG: 'Check the S3 API, endpoint and keys.', R2_EXPIRED: 'Upload has expired or finished.',
    verify: 'Verify and save', verifying: 'Verifying…', duplicate: 'Account already added. Update its token from the account panel.',
    confirmRemove: 'Remove the connection for {name}? All buckets and files will remain on Cloudflare.',
    count: 'Buckets · {count}', total: 'Account capacity', used: 'Used',
    partial: 'Some metrics are missing. Total usage and shares are unavailable.', noData: 'No data', noBuckets: 'No buckets in this account',
    legend: 'All buckets share 10 GB. Rings show usage against that quota. Select a bucket for details or upload.',
    region: 'Location', jurisdiction: 'Jurisdiction', storage: 'Default storage class', created: 'Created',
    measured: 'Measured at', objects: 'Objects', uploads: 'Incomplete multipart uploads', payload: 'Payload', metadata: 'Metadata',
    failed: 'Unable to load or save. Please try again.',
    R2_ACCESS: 'Check the account ID, API token and R2 read permissions.', R2_ANALYTICS: 'Cannot read usage. Check Account Analytics read access.',
    R2_KEY: 'Configure a fixed TOTP_ENCRYPTION_KEY on the server first.', R2_DECRYPT: 'Cannot decrypt the token. Update the account.',
    R2_LIMIT: 'Cloudflare rate limit reached. Refresh later.', R2_API: 'Cannot read Cloudflare data. Refresh later.',
    R2_MISSING: 'Account removed. Reload this page.', R2_INPUT: 'Enter a valid account ID and API token.'
  }
}
