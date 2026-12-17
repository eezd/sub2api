export default {
  imageWorkbench: {
    canvas: {
      title: 'Infinite canvas', projects: 'Projects', unsaved: 'Unsaved canvas', name: 'Project name', new: 'New canvas', save: 'Save', delete: 'Delete canvas', import: 'Import project', add: 'Add to canvas', dirty: 'Unsaved changes', untitled: 'Untitled canvas', reload: 'Reload canvas',
      importHint: 'Explicitly import an upstream text-only v4 ZIP project. External media and unknown formats are rejected; browser data is never read or overwritten.',
      discard: 'Discard unsaved canvas changes?', deleteConfirm: 'Delete this canvas? Media used elsewhere will remain.', invalid: 'Invalid project: use a name of 1–100 characters and at most 500 nodes. Imported projects must contain text only.',
      overQuota: 'Workspace is over its limit. Existing data remains readable and deletable; uploads, imports, generation and storage growth are blocked. You may save changes that do not increase storage.'
    },
    admin: { title: 'Infinite canvas management', hint: 'Limits cover canvas data and unique workspace media. Lowering a limit never deletes existing data.', search: 'Search users', user: 'User', usage: 'Used + reserved', limit: 'Capacity (bytes, 0–1 TiB)', actions: 'Actions', lowerWarning: 'This limit is below current usage plus reservations. Data will remain; new storage will be blocked. Continue?', empty: 'No matching users', pages: 'Pagination', previous: 'Previous', next: 'Next', forbidden: 'Administrator access required' },

    loading: 'Loading…',
    fullscreen: 'Full screen', exitFullscreen: 'Exit full screen',
    title: 'Image Workbench', intro: 'This site’s gateway · Create images using your own API key, prompts, and reference images.',
    refreshModels: 'Refresh models', unusedDrafts: 'Unused uploads (count toward storage)', add: 'Add', deleteDraft: 'Delete',
    key: 'API key', selectKey: 'Select your API key', protocol: 'API protocol', model: 'Model', selectModel: 'Select a model',
    modelHint: 'A listed model may not support image generation. Available features and parameters depend on your group.',
    prompt: 'Prompt', promptPlaceholder: 'Describe your image, up to 8000 characters', size: 'Size', quality: 'Quality', ratio: 'Aspect ratio', resolution: 'Resolution',
    auto: 'Auto', low: 'Low', medium: 'Medium', high: 'High', count: 'Image count',
    references: 'References', upload: 'Upload images', referenceHint: 'Upload, drop, or paste PNG / JPEG / WebP images here; up to 20 MiB each and 5 images.',
    removeReference: 'Remove reference', referenceCount: 'Up to 5 reference images. Remove an image first.', fileError: 'Choose a nonempty PNG, JPEG, or WebP image no larger than 20 MiB.',
    storage: 'Workspace storage {used} / {limit} MB, {reserved} MB reserved (separate from Chat)',
    reserveHint: 'This task reserves up to {size} MB; actual sizes are counted after completion. Remove history or references if storage is full.',
    generate: 'Generate', processing: 'Processing…', running: 'Generating in background', waiting: 'Waiting for image…',
    billingNotice: 'Your selected key’s normal group pricing applies. Tasks continue after leaving the page. Failures are not retried automatically; cancellation may still incur charges.',
    results: 'Results', empty: 'Enter a prompt and select a model to start creating.', resultAlt: 'Generated image {n}', download: 'Download', useReference: 'Use as reference', reuse: 'Reuse settings',
    cancel: 'Cancel task', cancelling: 'Cancellation requested. Wait for the task to stop; upstream charges may already apply.',
    history: 'History', noHistory: 'No generation history', more: 'Load more', delete: 'Delete record and unshared images', retryDelete: 'Retry deletion',
    deleteConfirm: 'Delete this task and images used only by it? Images referenced by other tasks will remain.', close: 'Close', preview: 'Image preview',
    checkSubmission: 'Check this submission (no duplicate generation)', networkError: 'Request failed. Check your connection and try again.',
    status: { running: 'Generating', pending: 'Pending', complete: 'Complete', partial: 'Partial success', failed: 'Failed', cancelled: 'Cancelled', interrupted: 'Interrupted' }
  }
}
