import { isTerminal } from '../api/client'
import type { Upload } from '../lib/useUploads'
import { names, photos } from '../lib/wording'
import ErrorMessage from './ErrorMessage'

type Props = { rows: Upload[]; onRetry: (rows: Upload[]) => void; onDismiss: (rows: Upload[]) => void }

// One line for however many files are uploading, and one for each reason some
// of them failed.
export default function UploadLine({ rows, onRetry, onDismiss }: Props) {
  const batch = rows.filter((r) => typeof r.outcome === 'string')
  const done = batch.filter((r) => r.outcome === 'done').length
  const running = done < batch.length
  const failures = new Map<string, Upload[]>()
  for (const r of rows) {
    if (typeof r.outcome === 'string') continue
    // Failures that trying again may fix all read the same.
    const reason = isTerminal(r.outcome.error) ? r.outcome.error : ''
    failures.set(reason, [...(failures.get(reason) ?? []), r])
  }

  return (
    <div className="uploads">
      {running && (
        <>
          <p>
            Uploading {done + 1} of {batch.length}
          </p>
          <progress
            value={batch.reduce((sum, r) => sum + r.progress, 0)}
            max={batch.length}
            aria-label="Upload progress"
          />
        </>
      )}
      <p role="status" className="muted">
        {!running && done > 0 && `${photos(done)} added.`}
      </p>
      {[...failures].map(([reason, failed]) => (
        <p key={reason} className="upload-failure">
          <span role={reason ? undefined : 'alert'}>{names(failed.map((r) => r.file.name))} didn't upload.</span>
          {reason && <ErrorMessage code={reason} />}
          {!reason && (
            <button type="button" className="text-button" onClick={() => onRetry(failed)}>
              Try again
            </button>
          )}
          <button type="button" className="text-button quiet" onClick={() => onDismiss(failed)}>
            Dismiss
          </button>
        </p>
      ))}
    </div>
  )
}
