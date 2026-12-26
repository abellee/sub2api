export default {
  mediaLibrary: {
    copyTaskID: 'Copy task ID', upstreamRetentionHint: 'Link availability depends on the provider. Download a copy in time.',
    title: 'My Creations', loadMore: 'Load more',
    description: 'Track image and video generation, preview results and download files.',
    taskID: 'Task ID', createdAt: 'Created', completedAt: 'Finished', status: 'Status', taskProgress: 'Progress', files: 'Files', save: 'Download',
    states: { queued: 'Queued', submitting: 'Submitting', processing: 'Generating', downloading: 'Processing', recovery_required: 'In review', succeeded: 'Succeeded', failed: 'Failed', interrupted: 'Interrupted' },
    updateError: 'Could not update progress. Retrying…',
    refresh: 'Refresh creations', clearAll: 'Clear all', filter: 'Media type', all: 'All', image: 'Images', video: 'Videos',
    retentionHint: 'Files expire automatically. Save a copy in time.', noExpiry: 'Kept indefinitely', expired: 'Expired, awaiting cleanup',
    retentionDurationHint: 'Files are kept for {minutes} minutes, then deleted automatically. Save a copy in time.', retentionForever: 'Files are kept indefinitely without automatic expiration.',
    retentionNoExpiry: 'Files have no time-based expiration', diskPressureHint: 'Images may be removed earlier when disk usage exceeds {percent}%',
    remaining: '{time} left', days: '{count}d',
    empty: 'No tasks yet', emptyHint: 'After submitting an image or video task, you can track its progress and view the result here.',
    loadError: 'Could not load your creations. Please try again.', deleteError: 'Deletion incomplete. The remaining files can be retried.',
    clearTitle: 'Clear all creations?', deleteTitle: 'Delete file',
    clearConfirm: 'Immediately delete all images and videos, including creations that have not loaded yet? This cannot be undone.',
    deleteConfirm: 'Delete this file immediately? This cannot be undone.', deleteNow: 'Delete now',
    clearing: 'Clearing creations', clearFinished: 'Cleanup finished', progress: 'Processed {done} / {total}',
    deletedCount: '{count} files deleted', failedCount: '{count} files could not be deleted. You can retry.',
    busyCount: '{count} of these files are still being transferred. Stop downloads or previews, then retry.',
    collecting: 'Finding all creations…', clearIncomplete: 'Cleanup incomplete', clearLoadError: 'Could not load all creations. No deletion has started. Please retry.',
    batchHint: 'Deleting 10 files per batch. Please keep this page open.', preview: 'Preview', previous: 'Previous creation', next: 'Next creation',
    download: 'Download file',
    previewTools: 'Preview tools', zoomIn: 'Zoom in', zoomOut: 'Zoom out', rotate: 'Rotate clockwise', resetView: 'Reset zoom and rotation',
    openPreview: 'Preview {name}', previewError: 'Thumbnail unavailable. Click to try the preview.', generatedFile: 'Generated creation'
  }
}
