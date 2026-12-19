import { ApiError } from '../api/client'

export function errorCode(err: unknown): string {
  return err instanceof ApiError ? err.code : 'unknown'
}

// Shows the sentence for a failure code; "Upload failed." is the catch-all.
export default function ErrorMessage({ code, fallback = 'Upload failed.' }: { code: string; fallback?: string }) {
  switch (code) {
    case 'storage_full':
      return <span role="alert">Your Google Drive is full. Free up space and try again.</span>
    case 'reconnect_required':
      return (
        <span role="alert">
          Palla lost access to your Google Drive. <a href="/auth/google">Reconnect Google</a>
        </span>
      )
    case 'unsupported_type':
      return <span role="alert">Only JPEG and PNG photos are supported.</span>
    case 'too_large':
      return <span role="alert">This file is too large.</span>
    default:
      return <span role="alert">{fallback}</span>
  }
}
